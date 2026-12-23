-- +goose Up
-- A saved view: a name, a layout and a set of filters on a project's work items.
-- "shared" views are seen by everyone who can see the project, "private" ones only by their owner.
CREATE TABLE views (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    name         text NOT NULL,
    layout       text NOT NULL DEFAULT 'list' CHECK (layout IN ('list', 'board', 'table')),
    filters      jsonb NOT NULL DEFAULT '{}',
    visibility   text NOT NULL DEFAULT 'shared' CHECK (visibility IN ('shared', 'private')),
    owner_id     uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    CHECK (jsonb_typeof(filters) = 'object')
);
-- A name is unique among the views a person can see together: shared names project-wide, private names per owner.
CREATE UNIQUE INDEX views_shared_name_idx ON views (project_id, lower(name)) WHERE visibility = 'shared';
CREATE UNIQUE INDEX views_private_name_idx ON views (project_id, owner_id, lower(name)) WHERE visibility = 'private';

-- +goose Down
DROP TABLE views;
