-- +goose Up
-- A milestone belongs to a project itself (module_id NULL) or to one of its modules, in a fixed order. A work item has
-- at most one project milestone and one milestone per module (milestone_items.module_id repeats the milestone's module
-- so the database can enforce that).
CREATE TABLE milestones (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    module_id    uuid,
    name         text NOT NULL,
    description  text NOT NULL DEFAULT '',
    target_date  date,
    position     integer NOT NULL,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, project_id, module_id) REFERENCES modules (workspace_id, project_id, id) ON DELETE CASCADE,
    UNIQUE (workspace_id, project_id, id)
);
CREATE UNIQUE INDEX milestones_name_idx ON milestones (project_id, coalesce(module_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name));
CREATE UNIQUE INDEX milestones_position_idx ON milestones (project_id, coalesce(module_id, '00000000-0000-0000-0000-000000000000'::uuid), position);

CREATE TABLE milestone_items (
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    milestone_id uuid NOT NULL,
    module_id    uuid,
    work_item_id uuid NOT NULL,
    PRIMARY KEY (milestone_id, work_item_id),
    FOREIGN KEY (workspace_id, project_id, milestone_id) REFERENCES milestones (workspace_id, project_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, project_id, work_item_id) REFERENCES work_items (workspace_id, project_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX milestone_items_scope_idx ON milestone_items (work_item_id, coalesce(module_id, '00000000-0000-0000-0000-000000000000'::uuid));
CREATE INDEX milestone_items_item_idx ON milestone_items (work_item_id);

-- +goose Down
DROP TABLE milestone_items;
DROP TABLE milestones;
