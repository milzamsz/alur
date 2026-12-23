package realtime

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/outbox"
	"alur.work/v2/internal/platform/testdb"
)

func TestCursorsRoundTripAndRefuseNonsense(t *testing.T) {
	for _, c := range []Cursor{{0, 0}, {1, 1}, {274970, 3}, {18446744073709551615, 1 << 40}} {
		got, ok := ParseCursor(c.String())
		if !ok || got != c {
			t.Errorf("%v does not round trip: %v %v", c, got, ok)
		}
	}
	for _, bad := range []string{"", "1", "1.", ".1", "a.b", "1.2.3", "-1.2", "1.-2", "18446744073709551616.1", "1 .2"} {
		if _, ok := ParseCursor(bad); ok {
			t.Errorf("%q must be refused", bad)
		}
	}
	if !(Cursor{1, 9}).Less(Cursor{2, 0}) || !(Cursor{2, 1}).Less(Cursor{2, 2}) || (Cursor{2, 2}).Less(Cursor{2, 2}) || (Cursor{3, 0}).Less(Cursor{2, 9}) {
		t.Error("cursor order is by transaction, then by sequence")
	}
}

func TestOnlyIdentifiersLeaveTheServer(t *testing.T) {
	e := Event{Type: "work_item.updated", Payload: map[string]any{
		"work_item_id": "w", "project_id": "p", "actor_id": "a", "title": "secret", "description": "secret", "labels": []any{"x"},
		"assigned": []any{"u"}, "identifier": "APP-1", "user_id": "u", "version": 3,
	}}
	got := e.Public()
	if len(got) != 4 || got["type"] != "work_item.updated" || got["work_item_id"] != "w" || got["project_id"] != "p" || got["actor_id"] != "a" {
		t.Fatalf("public form: %v", got)
	}
}

func workspace(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	user, ws := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email) VALUES ($1, $2)`, user, user.String()+"@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspaces (id, slug, name, created_by) VALUES ($1, $2, 'W', $3)`, ws, "w"+ws.String()[:8], user); err != nil {
		t.Fatal(err)
	}
	return ws
}

func start(t *testing.T, h *Hub) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = h.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func recv(t *testing.T, s *Sub, within time.Duration) (Event, bool) {
	t.Helper()
	select {
	case e, ok := <-s.C:
		return e, ok
	case <-time.After(within):
		return Event{}, false
	}
}

// The property the whole stream rests on. Two transactions write events; the later one commits first. A reader
// that follows the sequence alone would deliver the later event, move past it, and never deliver the earlier
// one. The hub must hold back until the earlier transaction has finished, then deliver both in order.
func TestACommitThatOvertakesAnEarlierOneLosesNothing(t *testing.T) {
	pool := testdb.New(t)
	ws := workspace(t, pool)
	h := &Hub{Pool: pool, Poll: 20 * time.Millisecond}
	start(t, h)
	sub, _, err := h.Subscribe(context.Background(), ws, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer t1.Rollback(ctx)                                                              // a failed assertion must not leave a transaction open, which would block the cleanup
	if err := outbox.InsertStream(ctx, t1, ws, "first", map[string]any{}); err != nil { // the lower number
		t.Fatal(err)
	}
	t2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer t2.Rollback(ctx)
	if err := outbox.InsertStream(ctx, t2, ws, "second", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if err := t2.Commit(ctx); err != nil { // commits first
		t.Fatal(err)
	}
	if e, ok := recv(t, sub, 400*time.Millisecond); ok {
		t.Fatalf("%q delivered while an earlier transaction was still open: a reader that moved past it would lose the first", e.Type)
	}
	if err := t1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	a, ok1 := recv(t, sub, 3*time.Second)
	b, ok2 := recv(t, sub, 3*time.Second)
	if !ok1 || !ok2 || a.Type != "first" || b.Type != "second" || !a.Cursor.Less(b.Cursor) {
		t.Fatalf("after both commit: %v %v %v %v", a.Type, ok1, b.Type, ok2)
	}
	// and a transaction that rolls back is never told
	t3, _ := pool.Begin(ctx)
	_ = outbox.InsertStream(ctx, t3, ws, "never", map[string]any{})
	_ = t3.Rollback(ctx)
	if e, ok := recv(t, sub, 300*time.Millisecond); ok {
		t.Fatalf("a rolled back event was delivered: %q", e.Type)
	}
}

func TestEventsOfOtherWorkspacesAreNotGivenToAStream(t *testing.T) {
	pool := testdb.New(t)
	mine, theirs := workspace(t, pool), workspace(t, pool)
	h := &Hub{Pool: pool, Poll: 20 * time.Millisecond}
	start(t, h)
	sub, _, _ := h.Subscribe(context.Background(), mine, uuid.New())
	ctx := context.Background()
	_ = outbox.InsertStream(ctx, pool, theirs, "theirs", map[string]any{})
	_ = outbox.InsertStream(ctx, pool, mine, "mine", map[string]any{})
	e, ok := recv(t, sub, 3*time.Second)
	if !ok || e.Type != "mine" {
		t.Fatalf("first event: %q %v", e.Type, ok)
	}
	if e, ok := recv(t, sub, 300*time.Millisecond); ok {
		t.Fatalf("another workspace's event: %q", e.Type)
	}
}

func TestASlowStreamIsCutOffInsteadOfHoldingTheOthersBack(t *testing.T) {
	pool := testdb.New(t)
	ws := workspace(t, pool)
	dropped := 0.0
	h := &Hub{Pool: pool, Poll: 20 * time.Millisecond, Buffer: 2, Dropped: func(d float64) { dropped += d }}
	start(t, h)
	// Another transaction of the cluster that has written something and is still open, as one is whenever other tests run
	// at the same time: events are only read once every older transaction is over, so those sent meanwhile become visible
	// together when it ends. The test must hold in that case too.
	holder, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(context.Background(), `CREATE TEMP TABLE hold_xid AS SELECT pg_current_xact_id()`); err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(800 * time.Millisecond); _ = holder.Commit(context.Background()) }()
	slow, _, _ := h.Subscribe(context.Background(), ws, uuid.New())
	quick, _, _ := h.Subscribe(context.Background(), ws, uuid.New())
	ctx := context.Background()
	received := make(chan struct{}, 8)
	go func() {
		for range quick.C {
			received <- struct{}{}
		}
	}()
	// One event at a time, each awaited before the next is sent. The hub hands a whole batch to every stream without
	// waiting, and a stream whose buffer (2 here) overflows is cut off, so if several events became visible together
	// (they do when the machine is busy and the oldest open transaction of the cluster lags) the quick stream would be
	// cut off as well and the test would wait for events that never come, however long it waited. With one event in
	// flight a batch is one event; only the stream nobody reads can overflow.
	for i := 1; i <= 6; i++ {
		_ = outbox.InsertStream(ctx, pool, ws, "e", map[string]any{})
		select {
		case <-received:
		case <-time.After(20 * time.Second):
			t.Fatalf("event %d never reached the quick stream: it was held back by the slow one, or cut off itself", i)
		}
	}
	n := 0
	for range slow.C { // closed by the hub once it fell behind
		n++
	}
	if !slow.Dropped() || n > 2 || h.Open() != 1 {
		t.Fatalf("slow stream: dropped=%v after %d events, %d open", slow.Dropped(), n, h.Open())
	}
	h.Unsubscribe(slow) // letting go of a stream the hub already cut off is safe
	if dropped != 1 {
		t.Fatalf("dropped counted %v times", dropped)
	}
}

func TestStreamsAreCountedAndLimited(t *testing.T) {
	pool := testdb.New(t)
	ws := workspace(t, pool)
	h := &Hub{Pool: pool, Poll: 20 * time.Millisecond, MaxPerUser: 2, MaxTotal: 3}
	start(t, h)
	ctx := context.Background()
	u1, u2 := uuid.New(), uuid.New()
	a, _, _ := h.Subscribe(ctx, ws, u1)
	if _, _, err := h.Subscribe(ctx, ws, u1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Subscribe(ctx, ws, u1); err != ErrTooMany {
		t.Fatalf("a third stream for one person: %v", err)
	}
	if _, _, err := h.Subscribe(ctx, ws, u2); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Subscribe(ctx, ws, uuid.New()); err != ErrTooMany {
		t.Fatalf("over the total: %v", err)
	}
	h.Unsubscribe(a)
	h.Unsubscribe(a) // twice is harmless
	if h.Open() != 2 {
		t.Fatalf("open = %d", h.Open())
	}
	if _, _, err := h.Subscribe(ctx, ws, u1); err != nil {
		t.Fatalf("a slot that was given back: %v", err)
	}
}

// Rows that carry a transaction number from another cluster (a restored backup) must neither be told nor stop
// the new events behind them.
func TestRowsFromAnotherClusterAreNeitherToldNorBlocking(t *testing.T) {
	pool := testdb.New(t)
	ws := workspace(t, pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO outbox_events (id, workspace_id, event_type, payload, tx_id) VALUES ($1, $2, 'restored', '{}', '18446744073709551000'::xid8)`, uuid.New(), ws); err != nil {
		t.Fatal(err)
	}
	h := &Hub{Pool: pool, Poll: 20 * time.Millisecond}
	start(t, h)
	sub, _, _ := h.Subscribe(ctx, ws, uuid.New())
	_ = outbox.InsertStream(ctx, pool, ws, "fresh", map[string]any{})
	e, ok := recv(t, sub, 3*time.Second)
	if !ok || e.Type != "fresh" {
		t.Fatalf("after a restored row: %q %v", e.Type, ok)
	}
	if e, ok := recv(t, sub, 300*time.Millisecond); ok {
		t.Fatalf("a restored row was told: %q", e.Type)
	}
}

func TestStoppingTheHubEndsEveryStream(t *testing.T) {
	pool := testdb.New(t)
	ws := workspace(t, pool)
	h := &Hub{Pool: pool, Poll: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = h.Run(ctx); close(done) }()
	sub, _, err := h.Subscribe(context.Background(), ws, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	<-done
	select {
	case _, open := <-sub.C:
		if open {
			t.Fatal("an event after shutdown")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a stream stayed open after the hub stopped")
	}
	if sub.Dropped() {
		t.Fatal("a shutdown is not a slow consumer")
	}
}
