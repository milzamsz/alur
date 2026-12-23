-- +goose Up
-- A template fills the form that creates a work item: a title, a description and a priority to start from.
-- Per project; project admins manage them, anyone who can create work items there can use them.
CREATE TABLE work_item_templates (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    name         text NOT NULL,
    title        text NOT NULL DEFAULT '',
    description  text NOT NULL DEFAULT '',
    priority     text NOT NULL DEFAULT 'none' CHECK (priority IN ('urgent', 'high', 'medium', 'low', 'none')),
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX work_item_templates_name_idx ON work_item_templates (project_id, lower(name));

-- +goose Down
DROP TABLE work_item_templates;
