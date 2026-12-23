-- +goose Up
-- More things the assistant does for someone: writing text into a page, and an agent running by itself.
ALTER TABLE ai_usage DROP CONSTRAINT ai_usage_kind_check;
ALTER TABLE ai_usage ADD CONSTRAINT ai_usage_kind_check CHECK (kind IN ('ask', 'summary', 'suggest', 'write', 'agent'));
ALTER TABLE ai_usage ADD COLUMN agent_id uuid;

-- +goose Down
ALTER TABLE ai_usage DROP COLUMN agent_id;
ALTER TABLE ai_usage DROP CONSTRAINT ai_usage_kind_check;
ALTER TABLE ai_usage ADD CONSTRAINT ai_usage_kind_check CHECK (kind IN ('ask', 'summary', 'suggest'));
