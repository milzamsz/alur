-- +goose Up
-- A teamspace groups people and projects that work together. It is a way to find and follow them; it changes
-- nobody's access to a project.
CREATE TABLE teamspaces (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         text NOT NULL,
    description  text NOT NULL DEFAULT '',
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX teamspaces_name_idx ON teamspaces (workspace_id, lower(name));

CREATE TABLE teamspace_members (
    teamspace_id uuid NOT NULL REFERENCES teamspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    PRIMARY KEY (teamspace_id, user_id)
);

CREATE TABLE teamspace_projects (
    teamspace_id uuid NOT NULL REFERENCES teamspaces(id) ON DELETE CASCADE,
    project_id   uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    PRIMARY KEY (teamspace_id, project_id)
);

-- +goose Down
DROP TABLE teamspace_projects;
DROP TABLE teamspace_members;
DROP TABLE teamspaces;
