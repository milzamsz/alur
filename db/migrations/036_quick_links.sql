-- +goose Up
-- A link a person keeps on their Home. Private to them, per workspace.
CREATE TABLE quick_links (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    owner_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title        text NOT NULL,
    url          text NOT NULL CHECK (url ~ '^https?://' AND length(url) <= 2000),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX quick_links_owner_idx ON quick_links (workspace_id, owner_id, created_at DESC);

-- +goose Down
DROP TABLE quick_links;
