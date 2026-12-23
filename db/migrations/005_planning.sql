-- +goose Up
CREATE TABLE cycles (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    name         text NOT NULL,
    description  text NOT NULL DEFAULT '',
    start_date   date,
    end_date     date,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz,
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    UNIQUE (workspace_id, project_id, id),
    -- A cycle has both dates or neither (a draft), and never ends before it starts.
    CHECK ((start_date IS NULL) = (end_date IS NULL)),
    CHECK (start_date IS NULL OR start_date <= end_date)
);
CREATE UNIQUE INDEX cycles_name_idx ON cycles (project_id, lower(name));

-- One cycle per work item, and only a cycle of the item's own project.
ALTER TABLE work_items ADD COLUMN cycle_id uuid;
ALTER TABLE work_items ADD FOREIGN KEY (workspace_id, project_id, cycle_id)
    REFERENCES cycles (workspace_id, project_id, id) ON DELETE SET NULL (cycle_id);
CREATE INDEX work_items_cycle_idx ON work_items (cycle_id) WHERE cycle_id IS NOT NULL;

CREATE TABLE modules (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    name         text NOT NULL,
    description  text NOT NULL DEFAULT '',
    status       text NOT NULL DEFAULT 'backlog' CHECK (status IN ('backlog', 'planned', 'in_progress', 'paused', 'completed', 'cancelled')),
    lead_id      uuid REFERENCES users(id),
    start_date   date,
    target_date  date,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz,
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    UNIQUE (workspace_id, project_id, id),
    CHECK (start_date IS NULL OR target_date IS NULL OR start_date <= target_date)
);
CREATE UNIQUE INDEX modules_name_idx ON modules (project_id, lower(name));

-- An item can be in several modules of its own project.
CREATE TABLE module_work_items (
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    module_id    uuid NOT NULL,
    work_item_id uuid NOT NULL,
    PRIMARY KEY (module_id, work_item_id),
    FOREIGN KEY (workspace_id, project_id, module_id) REFERENCES modules (workspace_id, project_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, project_id, work_item_id) REFERENCES work_items (workspace_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX module_work_items_item_idx ON module_work_items (work_item_id);

-- +goose Down
DROP TABLE module_work_items;
DROP TABLE modules;
ALTER TABLE work_items DROP COLUMN cycle_id;
DROP TABLE cycles;
