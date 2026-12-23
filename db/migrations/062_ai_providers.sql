-- +goose Up
-- The language models a workspace brought itself. An owner or admin adds one with its own key; the key is kept like a
-- webhook's secret and never read back. One is the default and answers every question; with none, the assistant uses
-- the model of the server, if it has one.
CREATE TABLE ai_providers (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('openai_compatible', 'anthropic')),
    name         text NOT NULL,
    base_url     text NOT NULL DEFAULT '',
    model        text NOT NULL,
    api_key      text NOT NULL DEFAULT '',
    is_default   boolean NOT NULL DEFAULT false,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_providers_ws_idx ON ai_providers (workspace_id, created_at);
CREATE UNIQUE INDEX ai_providers_default_idx ON ai_providers (workspace_id) WHERE is_default;

-- +goose Down
DROP TABLE ai_providers;
