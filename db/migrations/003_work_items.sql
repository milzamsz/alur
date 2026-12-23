-- +goose Up
ALTER TABLE projects ADD COLUMN item_sequence integer NOT NULL DEFAULT 0;
-- A state is only valid inside its own project, so make that checkable by a foreign key.
ALTER TABLE states ADD CONSTRAINT states_ws_project_id_key UNIQUE (workspace_id, project_id, id);

CREATE TABLE work_items (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    sequence     integer NOT NULL,
    title        text NOT NULL,
    description  text NOT NULL DEFAULT '',
    state_id     uuid NOT NULL,
    priority     text NOT NULL DEFAULT 'none' CHECK (priority IN ('urgent', 'high', 'medium', 'low', 'none')),
    parent_id    uuid,
    start_date   date,
    due_date     date,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    archived_at  timestamptz,
    UNIQUE (project_id, sequence),
    UNIQUE (workspace_id, id),
    UNIQUE (workspace_id, project_id, id),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, project_id, state_id) REFERENCES states (workspace_id, project_id, id),
    -- A parent lives in the same project.
    FOREIGN KEY (workspace_id, project_id, parent_id) REFERENCES work_items (workspace_id, project_id, id) ON DELETE SET NULL (parent_id),
    CHECK (start_date IS NULL OR due_date IS NULL OR start_date <= due_date),
    CHECK (parent_id IS NULL OR parent_id <> id)
);
CREATE INDEX work_items_project_idx ON work_items (project_id, sequence DESC);
CREATE INDEX work_items_state_idx ON work_items (project_id, state_id);
CREATE INDEX work_items_parent_idx ON work_items (parent_id) WHERE parent_id IS NOT NULL;

CREATE TABLE work_item_assignees (
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (work_item_id, user_id),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX work_item_assignees_user_idx ON work_item_assignees (user_id);

-- +goose Down
DROP TABLE work_item_assignees;
DROP TABLE work_items;
ALTER TABLE states DROP CONSTRAINT states_ws_project_id_key;
ALTER TABLE projects DROP COLUMN item_sequence;
