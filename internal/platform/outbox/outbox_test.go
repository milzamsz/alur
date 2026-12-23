package outbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platdb "alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/outbox"
	"alur.work/v2/internal/platform/testdb"
)

func TestEventIsDeliveredOnlyWhenTheChangeCommits(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	if err := outbox.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var ws, user = uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (id, email) VALUES ($1, 'a@example.com')`, []any{user}},
		{`INSERT INTO workspaces (id, slug, name, created_by) VALUES ($1, 'acme', 'Acme', $2)`, []any{ws, user}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var got []string
	var calls atomic.Int32
	bus, err := outbox.New(pool, map[string][]outbox.Handler{
		"project.created": {func(_ context.Context, e outbox.Event) error {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, string(e.Payload))
			calls.Add(1)
			return nil
		}},
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer bus.Stop(ctx)

	// Rolled back: nothing may be stored or delivered.
	_ = platdb.Tx(ctx, pool, func(tx pgx.Tx) error {
		if err := bus.Emit(ctx, tx, ws, "project.created", map[string]string{"name": "rolled back"}); err != nil {
			return err
		}
		return errors.New("abort")
	})
	// Committed: delivered once.
	if err := platdb.Tx(ctx, pool, func(tx pgx.Tx) error {
		return bus.Emit(ctx, tx, ws, "project.created", map[string]string{"name": "kept"})
	}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // give a wrongly enqueued job time to show up
	mu.Lock()
	defer mu.Unlock()
	var delivered map[string]string
	if len(got) != 1 || json.Unmarshal([]byte(got[0]), &delivered) != nil || delivered["name"] != "kept" {
		t.Fatalf("delivered %v", got)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events`).Scan(&n)
	if n != 1 {
		t.Fatalf("outbox rows = %d, want 1 (the rolled back event must not be stored)", n)
	}
}
