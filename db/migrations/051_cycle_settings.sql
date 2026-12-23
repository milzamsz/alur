-- +goose Up
-- How a project's cycles behave. With auto_rollover on, the work that is not finished when a cycle ends moves to the
-- next cycle by itself.
CREATE TABLE cycle_settings (
    workspace_id  uuid NOT NULL,
    project_id    uuid NOT NULL,
    auto_rollover boolean NOT NULL DEFAULT false,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE cycle_settings;
