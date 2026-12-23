-- name: ArchiveItem :exec
UPDATE work_items SET archived_at = now(), updated_at = now() WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: RestoreArchivedItem :exec
UPDATE work_items SET archived_at = NULL, updated_at = now() WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: TrashItem :exec
UPDATE work_items SET archived_at = COALESCE(archived_at, now()), deleted_at = now(), updated_at = now() WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: RestoreTrashedItem :execrows
UPDATE work_items SET archived_at = NULL, deleted_at = NULL, updated_at = now() WHERE workspace_id = $1 AND project_id = $2 AND id = $3 AND deleted_at IS NOT NULL;

-- name: PurgeItem :execrows
DELETE FROM work_items WHERE workspace_id = $1 AND project_id = $2 AND id = $3 AND deleted_at IS NOT NULL;

-- name: PurgeExpired :execrows
DELETE FROM work_items WHERE deleted_at < now() - interval '30 days';

-- name: ListArchivedItems :many
SELECT * FROM work_items WHERE workspace_id = $1 AND project_id = $2 AND archived_at IS NOT NULL AND deleted_at IS NULL ORDER BY archived_at DESC, id LIMIT 200;

-- name: ListTrashedItems :many
SELECT * FROM work_items WHERE workspace_id = $1 AND project_id = $2 AND deleted_at IS NOT NULL ORDER BY deleted_at DESC, id LIMIT 200;
