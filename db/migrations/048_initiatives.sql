-- +goose Up
-- An initiative gathers projects under one goal. It carries a status, a lead and a target date, shows how far the
-- work of its projects has come, and keeps a thread of status updates.
CREATE TABLE initiatives (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         text NOT NULL,
    description  text NOT NULL DEFAULT '',
    status       text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'completed', 'cancelled')),
    target_date  date,
    lead_id      uuid REFERENCES users(id) ON DELETE SET NULL,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX initiatives_name_idx ON initiatives (workspace_id, lower(name));

CREATE TABLE initiative_projects (
    initiative_id uuid NOT NULL REFERENCES initiatives(id) ON DELETE CASCADE,
    project_id    uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    workspace_id  uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    PRIMARY KEY (initiative_id, project_id)
);

CREATE TABLE initiative_updates (
    id            uuid PRIMARY KEY,
    initiative_id uuid NOT NULL REFERENCES initiatives(id) ON DELETE CASCADE,
    workspace_id  uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    author_id     uuid NOT NULL REFERENCES users(id),
    health        text NOT NULL CHECK (health IN ('on_track', 'at_risk', 'off_track')),
    body          text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX initiative_updates_idx ON initiative_updates (initiative_id, created_at DESC);

-- +goose Down
DROP TABLE initiative_updates;
DROP TABLE initiative_projects;
DROP TABLE initiatives;
