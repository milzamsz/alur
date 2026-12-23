-- +goose Up
-- Pages live either in a project (project_id set) or in the workspace wiki
-- (project_id null). scope_id is the project id or, for the wiki, the workspace id,
-- so a parent can be checked to be in the same place by one foreign key.
CREATE TABLE pages (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    project_id   uuid,
    scope_id     uuid NOT NULL,
    parent_id    uuid,
    title        text NOT NULL,
    content      text NOT NULL DEFAULT '',
    version      integer NOT NULL DEFAULT 1,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_by   uuid NOT NULL REFERENCES users(id),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz,
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    CHECK (scope_id = COALESCE(project_id, workspace_id)),
    CHECK (parent_id IS NULL OR parent_id <> id),
    CHECK (octet_length(content) <= 1048576),
    UNIQUE (workspace_id, scope_id, id),
    FOREIGN KEY (workspace_id, scope_id, parent_id) REFERENCES pages (workspace_id, scope_id, id) ON DELETE SET NULL (parent_id)
);
CREATE INDEX pages_scope_idx ON pages (workspace_id, scope_id, archived_at);

CREATE TABLE page_versions (
    page_id    uuid NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
    version    integer NOT NULL,
    title      text NOT NULL,
    content    text NOT NULL,
    created_by uuid NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (page_id, version)
);

-- +goose Down
DROP TABLE page_versions;
DROP TABLE pages;
