-- +goose Up
-- Work item types: a project can define kinds of work (Bug, Story, ...) with a name and an icon, and give each work
-- item one. An item with no type is the plain default. Deleting a type leaves its items without one.
CREATE TABLE work_item_types (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    name         text NOT NULL,
    icon         text NOT NULL DEFAULT '',
    position     integer NOT NULL DEFAULT 0,
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX work_item_types_name_idx ON work_item_types (project_id, lower(name));

ALTER TABLE work_items ADD COLUMN type_id uuid REFERENCES work_item_types (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE work_items DROP COLUMN type_id;
DROP TABLE work_item_types;
