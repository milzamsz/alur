-- +goose Up
-- One row per person to notify. event_id ties a row to the domain event that caused
-- it, so delivering the same event twice (at-least-once) never doubles a notification.
CREATE TABLE notifications (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    event_id     uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('comment', 'assigned')),
    actor_id     uuid REFERENCES users(id) ON DELETE SET NULL,
    project_id   uuid NOT NULL,
    work_item_id uuid NOT NULL,
    identifier   text NOT NULL,
    title        text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    read_at      timestamptz,
    UNIQUE (event_id, user_id, kind),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX notifications_user_idx ON notifications (workspace_id, user_id, created_at DESC);
CREATE INDEX notifications_unread_idx ON notifications (workspace_id, user_id) WHERE read_at IS NULL;

-- +goose Down
DROP TABLE notifications;
