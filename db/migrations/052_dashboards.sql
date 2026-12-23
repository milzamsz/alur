-- +goose Up
-- A dashboard is a page of widgets. Each widget is a chart of one analytics query; what it shows is worked out
-- for whoever looks at it, so it never shows work in a project they cannot see.
CREATE TABLE dashboards (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         text NOT NULL,
    visibility   text NOT NULL DEFAULT 'shared' CHECK (visibility IN ('shared', 'private')),
    owner_id     uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX dashboards_shared_name_idx ON dashboards (workspace_id, lower(name)) WHERE visibility = 'shared';
CREATE UNIQUE INDEX dashboards_private_name_idx ON dashboards (workspace_id, owner_id, lower(name)) WHERE visibility = 'private';

CREATE TABLE dashboard_widgets (
    id           uuid PRIMARY KEY,
    dashboard_id uuid NOT NULL REFERENCES dashboards(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    title        text NOT NULL,
    chart        text NOT NULL CHECK (chart IN ('bar', 'line', 'donut', 'number')),
    query        jsonb NOT NULL CHECK (jsonb_typeof(query) = 'object'),
    position     integer NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX dashboard_widgets_idx ON dashboard_widgets (dashboard_id, position, created_at);

-- +goose Down
DROP TABLE dashboard_widgets;
DROP TABLE dashboards;
