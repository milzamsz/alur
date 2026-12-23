-- +goose Up
-- What a person opened lately, newest first, so Home can offer to go back. One row per thing: opening it again
-- moves it to the top. Only the person's own list; what they may still open is decided when it is read.
CREATE TABLE recent_visits (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('work_item', 'page', 'project')),
    entity_id    uuid NOT NULL,
    visited_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id, kind, entity_id)
);
CREATE INDEX recent_visits_user_idx ON recent_visits (workspace_id, user_id, visited_at DESC);

-- +goose Down
DROP TABLE recent_visits;
