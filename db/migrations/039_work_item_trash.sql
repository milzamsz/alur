-- +goose Up
-- A deleted work item is kept for 30 days. It is also archived (archived_at is set with it), so everything that
-- already leaves archived items out leaves deleted ones out too; deleted_at is what tells the two apart.
ALTER TABLE work_items ADD COLUMN deleted_at timestamptz;
CREATE INDEX work_items_trash_idx ON work_items (deleted_at) WHERE deleted_at IS NOT NULL;

-- +goose Down
DROP INDEX work_items_trash_idx;
ALTER TABLE work_items DROP COLUMN deleted_at;
