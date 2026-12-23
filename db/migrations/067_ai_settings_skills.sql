-- +goose Up
-- What a workspace lets the assistant do: the assistant as a whole, agents, and memory. A workspace that never chose has
-- all of them on.
CREATE TABLE ai_settings (
    workspace_id   uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    enabled        boolean NOT NULL DEFAULT true,
    agents_enabled boolean NOT NULL DEFAULT true,
    memory_enabled boolean NOT NULL DEFAULT true,
    updated_at     timestamptz NOT NULL DEFAULT now()
);

-- A skill is a question kept under a short name, to ask with one click: the whole workspace's (written by owners and
-- admins) or a person's own.
CREATE TABLE ai_skills (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    scope        text NOT NULL CHECK (scope IN ('workspace', 'personal')),
    owner_id     uuid REFERENCES users(id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (name ~ '^[a-z0-9][a-z0-9-]{0,29}$'),
    description  text NOT NULL DEFAULT '' CHECK (length(description) <= 200),
    prompt       text NOT NULL CHECK (length(prompt) BETWEEN 3 AND 500),
    created_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((scope = 'personal') = (owner_id IS NOT NULL))
);
CREATE UNIQUE INDEX ai_skills_workspace_name_idx ON ai_skills (workspace_id, name) WHERE scope = 'workspace';
CREATE UNIQUE INDEX ai_skills_personal_name_idx ON ai_skills (workspace_id, owner_id, name) WHERE scope = 'personal';

-- +goose Down
DROP TABLE ai_skills;
DROP TABLE ai_settings;
