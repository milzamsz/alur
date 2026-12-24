-- name: InsertAttachment :one
INSERT INTO attachments (id, workspace_id, work_item_id, object_key, filename, content_type, size_bytes, created_by, embedded)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: CountAttachments :one
SELECT count(*)::int FROM attachments WHERE workspace_id = $1 AND work_item_id = $2;

-- name: ListReadyAttachments :many
SELECT * FROM attachments WHERE workspace_id = $1 AND work_item_id = $2 AND status = 'ready' ORDER BY created_at, id;

-- name: GetAttachment :one
SELECT * FROM attachments WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3;

-- name: MarkAttachmentReady :one
UPDATE attachments SET status = 'ready' WHERE workspace_id = $1 AND id = $2 AND status = 'pending' RETURNING *;

-- name: DeleteAttachment :exec
DELETE FROM attachments WHERE workspace_id = $1 AND id = $2;

-- name: ListEmbeddedAttachments :many
SELECT * FROM attachments WHERE workspace_id = $1 AND work_item_id = $2 AND embedded ORDER BY created_at, id;

-- name: MarkAttachmentSeen :exec
UPDATE attachments SET seen_in_text_at = now() WHERE workspace_id = $1 AND id = $2 AND seen_in_text_at IS NULL;

-- name: DeleteStaleAttachments :many
-- Uploads that were allowed more than an hour ago and never finished. One statement, so an upload completed meanwhile stays.
DELETE FROM attachments WHERE workspace_id = $1 AND work_item_id = $2 AND status = 'pending' AND created_at < now() - interval '1 hour' RETURNING object_key;
