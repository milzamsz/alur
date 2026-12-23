-- +goose Up
-- The things a person starred, shown in their sidebar. Private to the person and one workspace; what they may still
-- open is decided when the list is read, like recents.
CREATE TABLE favorites (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('work_item', 'page', 'project')),
    entity_id    uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id, kind, entity_id)
);
CREATE INDEX favorites_user_idx ON favorites (workspace_id, user_id, created_at DESC);

-- +goose Down
DROP TABLE favorites;
