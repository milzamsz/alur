-- +goose Up
-- A person's own way of arranging the sidebar: folders for their favorites, the place of each favorite among them,
-- and the order of the project list. All private to the person and one workspace, like the favorites themselves.
CREATE TABLE favorite_folders (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    position     int NOT NULL DEFAULT 0,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX favorite_folders_user_idx ON favorite_folders (workspace_id, user_id, position);

-- Deleting a folder leaves its favorites at the top level.
ALTER TABLE favorites
    ADD COLUMN folder_id uuid REFERENCES favorite_folders(id) ON DELETE SET NULL,
    ADD COLUMN position  int NOT NULL DEFAULT 0;

CREATE TABLE project_order (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    project_id   uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    position     int NOT NULL,
    PRIMARY KEY (workspace_id, user_id, project_id)
);

-- +goose Down
DROP TABLE project_order;
ALTER TABLE favorites DROP COLUMN position, DROP COLUMN folder_id;
DROP TABLE favorite_folders;
