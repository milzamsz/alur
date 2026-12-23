-- +goose Up
-- A release is a version of a project: a name, a day, notes, and the work items that went into it.
CREATE TABLE releases (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    project_id   uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name         text NOT NULL,
    notes        text NOT NULL DEFAULT '',
    status       text NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'released')),
    release_date date,
    released_at  timestamptz,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX releases_name_idx ON releases (project_id, lower(name));

CREATE TABLE release_items (
    release_id   uuid NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
    work_item_id uuid NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    PRIMARY KEY (release_id, work_item_id)
);

-- +goose Down
DROP TABLE release_items;
DROP TABLE releases;
