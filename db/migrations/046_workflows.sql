-- +goose Up
-- A workflow limits how work items move between states. A project without a row in project_workflows moves freely.
-- With one, a person who is not a project admin may only make the changes listed in workflow_rules, and a rule can
-- be for admins only. Admins can always move an item.
CREATE TABLE project_workflows (
    project_id   uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE workflow_rules (
    project_id    uuid NOT NULL REFERENCES project_workflows (project_id) ON DELETE CASCADE,
    from_state_id uuid NOT NULL REFERENCES states (id) ON DELETE CASCADE,
    to_state_id   uuid NOT NULL REFERENCES states (id) ON DELETE CASCADE,
    admins_only   boolean NOT NULL DEFAULT false,
    PRIMARY KEY (project_id, from_state_id, to_state_id),
    CHECK (from_state_id <> to_state_id)
);

-- +goose Down
DROP TABLE workflow_rules;
DROP TABLE project_workflows;
