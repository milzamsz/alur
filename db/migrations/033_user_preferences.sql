-- +goose Up
-- What one person chose for themselves in one workspace: the order of the sidebar and what it hides, and the same
-- for the widgets of Home. Only that person reads or writes it.
CREATE TABLE user_preferences (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    nav          jsonb NOT NULL DEFAULT '{"order": [], "hidden": []}',
    home         jsonb NOT NULL DEFAULT '{"order": [], "hidden": []}',
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);

-- +goose Down
DROP TABLE user_preferences;
