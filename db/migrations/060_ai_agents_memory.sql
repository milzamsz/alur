-- +goose Up
-- What a workspace teaches its assistant: memories (short facts it should keep in mind) and agents (a name and the
-- standing instructions of a way of working, chosen when asking). Both are written by owners and admins.
CREATE TABLE ai_memories (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    body         text NOT NULL CHECK (length(body) BETWEEN 1 AND 500),
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE ai_agents (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    instructions text NOT NULL CHECK (length(instructions) BETWEEN 1 AND 2000),
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ai_agents_name_idx ON ai_agents (workspace_id, lower(name));

-- +goose Down
DROP TABLE ai_agents;
DROP TABLE ai_memories;
