-- +goose Up
-- A plan the assistant proposed in Build mode, kept with its message: the actions, and which of them the person has made
-- and where, so the plan is still there when the conversation is opened again and nothing is made twice.
ALTER TABLE ai_messages ADD COLUMN plan jsonb;

-- +goose Down
ALTER TABLE ai_messages DROP COLUMN plan;
