-- +goose Up
-- One row for every time the assistant answered someone: who, in which workspace, and what for. It is only counted,
-- never the question or the answer.
CREATE TABLE ai_usage (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('ask', 'summary', 'suggest')),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_usage_ws_idx ON ai_usage (workspace_id, created_at);
CREATE INDEX ai_usage_user_idx ON ai_usage (workspace_id, user_id, created_at);

-- +goose Down
DROP TABLE ai_usage;
