// Package outbox records domain events inside the caller's transaction and
// delivers them through River, so an event is delivered if and only if the
// change that raised it committed.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgconn"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// Event is one domain event as handlers receive it.
type Event struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	Type        string
	Payload     json.RawMessage
}

// Handler reacts to one event type. It must be safe to run more than once for
// the same event: delivery is at least once.
type Handler func(ctx context.Context, e Event) error

type deliverArgs struct {
	EventID uuid.UUID `json:"event_id"`
}

func (deliverArgs) Kind() string { return "outbox.deliver" }

type worker struct {
	river.WorkerDefaults[deliverArgs]
	pool     *pgxpool.Pool
	handlers map[string][]Handler
	log      *slog.Logger
}

func (w *worker) Work(ctx context.Context, job *river.Job[deliverArgs]) error {
	var e Event
	err := w.pool.QueryRow(ctx,
		`SELECT id, workspace_id, event_type, payload FROM outbox_events WHERE id = $1`, job.Args.EventID).
		Scan(&e.ID, &e.WorkspaceID, &e.Type, &e.Payload)
	if err != nil {
		return err
	}
	for _, h := range w.handlers[e.Type] {
		if err := h(ctx, e); err != nil {
			return fmt.Errorf("handle %s: %w", e.Type, err)
		}
	}
	return nil
}

// Bus enqueues and delivers events.
type Bus struct {
	client *river.Client[pgx.Tx]
}

// Migrate applies River's own schema. Run it with the app's migrations.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	_, err = m.Migrate(ctx, rivermigrate.DirectionUp, nil)
	return err
}

// New builds a Bus. Call Start to begin delivering; an API-only process can
// skip Start and still Emit.
func New(pool *pgxpool.Pool, handlers map[string][]Handler, log *slog.Logger) (*Bus, error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &worker{pool: pool, handlers: handlers, log: log})
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}},
		Workers: workers,
		Logger:  log,
		// On a stop signal, let running handlers finish: one that is cut off runs again and repeats its webhook
		// calls. Docker kills a container after 10 seconds, so give up just before that.
		SoftStopTimeout: 8 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	return &Bus{client: c}, nil
}

// Start begins delivering jobs. Stop with Stop.
func (b *Bus) Start(ctx context.Context) error { return b.client.Start(ctx) }

// Stop waits for running jobs to finish.
func (b *Bus) Stop(ctx context.Context) error { return b.client.Stop(ctx) }

// Emit stores the event and enqueues its delivery in tx. Both commit or neither does.
func (b *Bus) Emit(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, eventType string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	id := uuid.New()
	if _, err := tx.Exec(ctx,
		`INSERT INTO outbox_events (id, workspace_id, event_type, payload) VALUES ($1, $2, $3, $4)`,
		id, workspaceID, eventType, raw); err != nil {
		return err
	}
	_, err = b.client.InsertTx(ctx, tx, deliverArgs{EventID: id}, nil)
	return err
}

// Execer is what InsertStream needs: a pool or a transaction.
type Execer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// InsertStream stores an event for the live stream only: no handler is run for it. Use it for a signal that
// exists to tell open browsers to look again, such as a new notification. It is at-least-once like the rest,
// and a repeat only makes a browser look twice.
func InsertStream(ctx context.Context, q Execer, workspaceID uuid.UUID, eventType string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO outbox_events (id, workspace_id, event_type, payload) VALUES ($1, $2, $3, $4)`,
		uuid.New(), workspaceID, eventType, raw)
	return err
}
