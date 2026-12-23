-- +goose Up
-- A file attached to a wiki or project page. The bytes live in the bucket under object_key; a row is 'pending' from the
-- moment an upload is allowed until the application has seen the object with the size that was announced.
CREATE TABLE page_files (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    page_id      uuid NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
    object_key   text NOT NULL UNIQUE,
    filename     text NOT NULL,
    content_type text NOT NULL,
    size_bytes   bigint NOT NULL CHECK (size_bytes > 0),
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready')),
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX page_files_page_idx ON page_files (page_id, created_at);

-- +goose Down
DROP TABLE page_files;
