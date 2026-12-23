-- +goose Up
-- Every domain event is written here in the same transaction as the change that
-- caused it. A River job (enqueued in that same transaction) delivers it, so an
-- event exists exactly when its change was committed.
CREATE TABLE outbox_events (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    event_type   text NOT NULL,
    payload      jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX outbox_events_ws_idx ON outbox_events (workspace_id, created_at);

-- +goose Down
DROP TABLE outbox_events;
