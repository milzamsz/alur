-- +goose Up
-- A status update on a module: how it is going (health), a text, and the module's progress at that moment.
-- The progress is shown only when it moved more than 2 points since the update before (progress_shown).
CREATE TABLE module_updates (
    id             uuid PRIMARY KEY,
    workspace_id   uuid NOT NULL,
    project_id     uuid NOT NULL,
    module_id      uuid NOT NULL,
    author_id      uuid NOT NULL REFERENCES users(id),
    health         text NOT NULL CHECK (health IN ('on_track', 'at_risk', 'off_track')),
    body           text NOT NULL DEFAULT '',
    progress       integer NOT NULL CHECK (progress BETWEEN 0 AND 100),
    progress_shown boolean NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, project_id, module_id) REFERENCES modules (workspace_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX module_updates_module_idx ON module_updates (module_id, created_at DESC, id DESC);
CREATE INDEX module_updates_workspace_idx ON module_updates (workspace_id, created_at DESC, id DESC);

-- +goose Down
DROP TABLE module_updates;
