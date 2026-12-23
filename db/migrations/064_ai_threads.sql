-- +goose Up
-- A conversation with the assistant, private to the person who had it: its title and its messages in order. An
-- answer keeps the sources it was drawn from, so a conversation read later still shows where each answer came from.
CREATE TABLE ai_threads (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title        text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_threads_user_idx ON ai_threads (workspace_id, user_id, updated_at DESC);

CREATE TABLE ai_messages (
    id         uuid PRIMARY KEY,
    thread_id  uuid NOT NULL REFERENCES ai_threads(id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('user', 'assistant')),
    body       text NOT NULL,
    sources    jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_messages_thread_idx ON ai_messages (thread_id, created_at);

-- +goose Down
DROP TABLE ai_messages;
DROP TABLE ai_threads;
