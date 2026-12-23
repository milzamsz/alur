-- +goose Up
-- A file attached to a work item. The bytes live in the bucket under object_key; this row says who may see them. A row is
-- 'pending' from the moment an upload is allowed until the application has seen the object in the bucket with the size
-- that was announced, and only then 'ready'. Nothing pending is ever listed or downloaded.
CREATE TABLE attachments (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    object_key   text NOT NULL UNIQUE,
    filename     text NOT NULL,
    content_type text NOT NULL,
    size_bytes   bigint NOT NULL CHECK (size_bytes > 0),
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready')),
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX attachments_item_idx ON attachments (work_item_id, created_at);

-- +goose Down
DROP TABLE attachments;
