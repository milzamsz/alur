-- +goose Up
-- A file a person attaches to a question for the assistant (an image or a PDF). It is put in the bucket straight from the
-- browser, confirmed, then bound to the message that carried it. Only its owner can read it back.
CREATE TABLE ai_attachments (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    object_key   text NOT NULL,
    filename     text NOT NULL,
    content_type text NOT NULL,
    size_bytes   bigint NOT NULL CHECK (size_bytes BETWEEN 1 AND 10485760),
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready')),
    message_id   uuid REFERENCES ai_messages(id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_attachments_message_idx ON ai_attachments (message_id) WHERE message_id IS NOT NULL;
CREATE INDEX ai_attachments_owner_idx ON ai_attachments (workspace_id, user_id, created_at DESC);

-- +goose Down
DROP TABLE ai_attachments;
