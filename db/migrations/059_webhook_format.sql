-- +goose Up
-- A webhook can post what a chat tool reads (Slack and the many tools that accept its incoming-webhook format)
-- instead of the full event.
ALTER TABLE webhooks ADD COLUMN format text NOT NULL DEFAULT 'json' CHECK (format IN ('json', 'slack'));

-- +goose Down
ALTER TABLE webhooks DROP COLUMN format;
