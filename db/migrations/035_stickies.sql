-- +goose Up
-- A quick note, private to its author and kept per workspace. The text is plain text with a little markup the
-- web app understands (**bold**, _italic_ and "- [ ] task" lines); the server only checks its size.
CREATE TABLE stickies (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    owner_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body         text NOT NULL DEFAULT '',
    color        text NOT NULL DEFAULT 'yellow' CHECK (color IN ('yellow', 'orange', 'red', 'pink', 'purple', 'blue', 'teal', 'green', 'gray')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX stickies_owner_idx ON stickies (workspace_id, owner_id, created_at DESC);

-- +goose Down
DROP TABLE stickies;
