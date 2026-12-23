-- +goose Up
-- Templates a workspace keeps for starting new work: a project (its description, icon, cover, features and labels), a
-- work item (a title, a description and a priority) or a wiki page (a title and its text). A template is only what to
-- start from; using one makes an ordinary project, work item or page.
CREATE TABLE workspace_templates (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('project', 'work_item', 'page')),
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    description  text NOT NULL DEFAULT '' CHECK (length(description) <= 300),
    data         jsonb NOT NULL DEFAULT '{}',
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX workspace_templates_name_idx ON workspace_templates (workspace_id, kind, lower(name));

-- +goose Down
DROP TABLE workspace_templates;
