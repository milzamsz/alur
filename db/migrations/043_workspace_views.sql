-- +goose Up
-- A saved view of the whole workspace: filters over the work items of every project the person can see. Separate from
-- the views of a project, whose filters name that project's states, cycles and modules.
CREATE TABLE workspace_views (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         text NOT NULL,
    layout       text NOT NULL DEFAULT 'list' CHECK (layout IN ('list', 'board', 'table')),
    filters      jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(filters) = 'object'),
    visibility   text NOT NULL DEFAULT 'shared' CHECK (visibility IN ('shared', 'private')),
    owner_id     uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX workspace_views_shared_name_idx ON workspace_views (workspace_id, lower(name)) WHERE visibility = 'shared';
CREATE UNIQUE INDEX workspace_views_private_name_idx ON workspace_views (workspace_id, owner_id, lower(name)) WHERE visibility = 'private';

-- +goose Down
DROP TABLE workspace_views;
