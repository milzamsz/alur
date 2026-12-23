-- +goose Up
-- A project can be published as a read-only page anyone with its link can open. The link is a random token the admins can
-- turn off or replace; a workspace has to allow it (public_projects, off until an owner or admin turns it on).
ALTER TABLE workspace_policies ADD COLUMN public_projects boolean NOT NULL DEFAULT false;

CREATE TABLE project_publications (
    project_id   uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    token        text NOT NULL UNIQUE,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE project_publications;
ALTER TABLE workspace_policies DROP COLUMN public_projects;
