-- +goose Up
-- An import brings work items into a project from a file. Each import remembers what it made, so it can be undone.
CREATE TABLE imports (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    project_id   uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    format       text NOT NULL CHECK (format IN ('csv', 'jira', 'plane')),
    status       text NOT NULL DEFAULT 'done' CHECK (status IN ('done', 'undone')),
    created      integer NOT NULL,
    skipped      integer NOT NULL,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX imports_project_idx ON imports (project_id, created_at DESC);

CREATE TABLE import_items (
    import_id uuid NOT NULL REFERENCES imports(id) ON DELETE CASCADE,
    sequence  integer NOT NULL,
    PRIMARY KEY (import_id, sequence)
);

-- +goose Down
DROP TABLE import_items;
DROP TABLE imports;
