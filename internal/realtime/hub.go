// Package realtime tells open browsers that something changed, over Server-Sent Events.
//
// The stream carries no data to show, only which thing changed (a project, a work item, a page, an inbox).
// A browser that hears it fetches the thing again through the normal API, where every permission check lives,
// so a missed or repeated signal can only make a browser look once too often or once too late, never see
// something it may not.
//
// Events come from the outbox in commit order (see migration 019). A browser that reconnects names the last
// event it saw and gets what it missed; when that is too much, or no longer makes sense, it is told to
// resynchronise instead and fetches everything again.
package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Cursor is a position in the event stream. It is written "tx.seq" and means nothing to a client.
type Cursor struct {
	Tx  uint64
	Seq int64
}

func (c Cursor) String() string {
	return strconv.FormatUint(c.Tx, 10) + "." + strconv.FormatInt(c.Seq, 10)
}

// Less says whether c comes before o.
func (c Cursor) Less(o Cursor) bool { return c.Tx < o.Tx || c.Tx == o.Tx && c.Seq < o.Seq }

// ParseCursor reads what String wrote.
func ParseCursor(s string) (Cursor, bool) {
	a, b, ok := strings.Cut(s, ".")
	if !ok {
		return Cursor{}, false
	}
	tx, err1 := strconv.ParseUint(a, 10, 64)
	seq, err2 := strconv.ParseInt(b, 10, 64)
	if err1 != nil || err2 != nil || seq < 0 {
		return Cursor{}, false
	}
	return Cursor{tx, seq}, true
}

// Event is one change, as the hub hands it to a stream.
type Event struct {
	Cursor      Cursor
	WorkspaceID uuid.UUID
	Type        string
	Payload     map[string]any
}

// shown is the only part of a payload that leaves the server: identifiers, never content.
var shown = []string{"project_id", "work_item_id", "page_id", "cycle_id", "module_id", "state_id", "comment_id", "actor_id"}

// Public is what a browser is told about an event.
func (e Event) Public() map[string]any {
	out := map[string]any{"type": e.Type}
	for _, k := range shown {
		if v, ok := e.Payload[k]; ok {
			out[k] = v
		}
	}
	return out
}

// Hub reads the outbox and gives each new event to the streams of its workspace.
type Hub struct {
	Pool *pgxpool.Pool
	// Poll is how often the outbox is read; 500 ms when zero.
	Poll time.Duration
	// MaxPerUser and MaxTotal bound the open streams; 10 and 2000 when zero.
	MaxPerUser, MaxTotal int
	// Buffer is how many events a stream may be behind before it is cut off and told to resynchronise.
	Buffer int
	// Opened and Dropped, when set, count streams for the metrics.
	Opened  func(delta float64)
	Dropped func(delta float64)

	mu     sync.Mutex
	head   Cursor
	subs   map[*Sub]struct{}
	byUser map[uuid.UUID]int
	ready  chan struct{}
	once   sync.Once
}

// Sub is one open stream.
type Sub struct {
	Workspace, User uuid.UUID
	C               chan Event
	dropped         atomic.Bool
}

// Dropped says whether the stream was cut off for being too slow.
func (s *Sub) Dropped() bool { return s.dropped.Load() }

func (h *Hub) init() {
	h.once.Do(func() {
		h.subs = map[*Sub]struct{}{}
		h.byUser = map[uuid.UUID]int{}
		h.ready = make(chan struct{})
		if h.Poll == 0 {
			h.Poll = 500 * time.Millisecond
		}
		if h.MaxPerUser == 0 {
			h.MaxPerUser = 10
		}
		if h.MaxTotal == 0 {
			h.MaxTotal = 2000
		}
		if h.Buffer == 0 {
			h.Buffer = 256
		}
	})
}

// Run reads the outbox until ctx ends, then cuts every stream.
func (h *Hub) Run(ctx context.Context) error {
	h.init()
	head, err := h.safeHead(ctx)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.head = head
	h.mu.Unlock()
	close(h.ready)
	t := time.NewTicker(h.Poll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			h.closeAll()
			return nil
		case <-t.C:
			h.step(ctx)
		}
	}
}

// step reads what is new and delivers it. It repeats while batches are full.
func (h *Hub) step(ctx context.Context) {
	for {
		h.mu.Lock()
		from := h.head
		h.mu.Unlock()
		evs, err := h.after(ctx, from, nil, nil, 500)
		if err != nil || len(evs) == 0 {
			return
		}
		h.mu.Lock()
		for _, e := range evs {
			h.head = e.Cursor
			for s := range h.subs {
				if s.Workspace != e.WorkspaceID {
					continue
				}
				select {
				case s.C <- e:
				default: // too slow: cut it off rather than hold the others back
					h.dropLocked(s)
				}
			}
		}
		h.mu.Unlock()
		if len(evs) < 500 {
			return
		}
	}
}

func (h *Hub) dropLocked(s *Sub) {
	if _, ok := h.subs[s]; !ok {
		return
	}
	s.dropped.Store(true)
	h.removeLocked(s)
	if h.Dropped != nil {
		h.Dropped(1)
	}
}

func (h *Hub) removeLocked(s *Sub) {
	if _, ok := h.subs[s]; !ok {
		return
	}
	delete(h.subs, s)
	if h.byUser[s.User]--; h.byUser[s.User] <= 0 {
		delete(h.byUser, s.User)
	}
	close(s.C)
	if h.Opened != nil {
		h.Opened(-1)
	}
}

func (h *Hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		h.removeLocked(s)
	}
}

// ErrTooMany says no more streams may be opened.
var ErrTooMany = fmt.Errorf("realtime: too many open streams")

// Subscribe opens a stream for a person in a workspace. It returns the position the stream starts from, so
// that what happened before it can be replayed and nothing is missed or told twice.
func (h *Hub) Subscribe(ctx context.Context, workspace, user uuid.UUID) (*Sub, Cursor, error) {
	h.init()
	select {
	case <-h.ready:
	case <-ctx.Done():
		return nil, Cursor{}, ctx.Err()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) >= h.MaxTotal || h.byUser[user] >= h.MaxPerUser {
		return nil, Cursor{}, ErrTooMany
	}
	s := &Sub{Workspace: workspace, User: user, C: make(chan Event, h.Buffer)}
	h.subs[s] = struct{}{}
	h.byUser[user]++
	if h.Opened != nil {
		h.Opened(1)
	}
	return s, h.head, nil
}

// Unsubscribe closes a stream. It is safe to call after the hub cut it off.
func (h *Hub) Unsubscribe(s *Sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(s)
}

// Open is the number of open streams, for tests and the metrics.
func (h *Hub) Open() int {
	h.init()
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Head is the newest position every stream has been given.
func (h *Hub) Head() Cursor {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.head
}

// Replay returns what happened in a workspace after from, up to to, or false when that is more than max events
// (a browser that was away for long is better off fetching everything again).
func (h *Hub) Replay(ctx context.Context, workspace uuid.UUID, from, to Cursor, max int) ([]Event, bool, error) {
	evs, err := h.after(ctx, from, &to, &workspace, max+1)
	if err != nil {
		return nil, false, err
	}
	if len(evs) > max {
		return nil, false, nil
	}
	return evs, true, nil
}

// safeHead is the newest event whose transaction has finished.
func (h *Hub) safeHead(ctx context.Context) (Cursor, error) {
	var tx string
	var seq int64
	err := h.Pool.QueryRow(ctx, `SELECT tx_id::text, seq FROM outbox_events
		WHERE tx_id < pg_snapshot_xmin(pg_current_snapshot()) ORDER BY tx_id DESC, seq DESC LIMIT 1`).Scan(&tx, &seq)
	if err == pgx.ErrNoRows {
		return Cursor{}, nil
	}
	if err != nil {
		return Cursor{}, err
	}
	n, _ := strconv.ParseUint(tx, 10, 64)
	return Cursor{n, seq}, nil
}

// after reads events after from whose transaction has finished, in commit order, optionally up to a cursor and
// within one workspace.
func (h *Hub) after(ctx context.Context, from Cursor, to *Cursor, workspace *uuid.UUID, limit int) ([]Event, error) {
	upTx, upSeq := "18446744073709551615", int64(1<<62)
	if to != nil {
		upTx, upSeq = strconv.FormatUint(to.Tx, 10), to.Seq
	}
	rows, err := h.Pool.Query(ctx, `SELECT tx_id::text, seq, workspace_id, event_type, payload FROM outbox_events
		WHERE (tx_id, seq) > ($1::text::xid8, $2::bigint) AND (tx_id, seq) <= ($3::text::xid8, $4::bigint)
		  AND tx_id < pg_snapshot_xmin(pg_current_snapshot()) AND ($5::uuid IS NULL OR workspace_id = $5)
		ORDER BY tx_id, seq LIMIT $6`,
		strconv.FormatUint(from.Tx, 10), from.Seq, upTx, upSeq, workspace, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var tx string
		var raw []byte
		if err := rows.Scan(&tx, &e.Cursor.Seq, &e.WorkspaceID, &e.Type, &raw); err != nil {
			return nil, err
		}
		e.Cursor.Tx, _ = strconv.ParseUint(tx, 10, 64)
		_ = json.Unmarshal(raw, &e.Payload)
		out = append(out, e)
	}
	return out, rows.Err()
}
