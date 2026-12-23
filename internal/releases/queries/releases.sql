-- name: Insert :one
INSERT INTO releases (id, workspace_id, project_id, name, notes, release_date, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: List :many
-- Releases of a project with how many work items they hold and how many of those are completed.
SELECT r.*,
  (SELECT count(*) FROM release_items ri JOIN work_items w ON w.id = ri.work_item_id WHERE ri.release_id = r.id AND w.deleted_at IS NULL)::int AS items,
  (SELECT count(*) FROM release_items ri JOIN work_items w ON w.id = ri.work_item_id JOIN states s ON s.id = w.state_id WHERE ri.release_id = r.id AND w.deleted_at IS NULL AND s.state_group = 'completed')::int AS completed
FROM releases r
WHERE r.workspace_id = $1 AND r.project_id = $2
ORDER BY (r.status = 'released'), r.release_date NULLS LAST, r.created_at DESC, r.id;

-- name: Get :one
SELECT * FROM releases WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: Update :one
UPDATE releases SET
    name         = COALESCE(sqlc.narg('name'), name),
    notes        = COALESCE(sqlc.narg('notes'), notes),
    status       = COALESCE(sqlc.narg('status'), status),
    release_date = CASE WHEN @set_date::bool THEN @release_date ELSE release_date END,
    released_at  = CASE WHEN sqlc.narg('status') = 'released' AND status <> 'released' THEN now()
                        WHEN sqlc.narg('status') = 'planned' THEN NULL ELSE released_at END,
    updated_at   = now()
WHERE workspace_id = @workspace_id AND project_id = @project_id AND id = @id
RETURNING *;

-- name: Delete :exec
DELETE FROM releases WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: ItemBySequence :one
SELECT id FROM work_items WHERE workspace_id = $1 AND project_id = $2 AND sequence = $3 AND deleted_at IS NULL;

-- name: AddItem :exec
INSERT INTO release_items (release_id, work_item_id, workspace_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: RemoveItem :exec
DELETE FROM release_items WHERE workspace_id = $1 AND release_id = $2 AND work_item_id = $3;

-- name: Items :many
SELECT w.sequence, w.title, s.state_group
FROM release_items ri
JOIN work_items w ON w.id = ri.work_item_id
JOIN states s ON s.id = w.state_id
WHERE ri.workspace_id = $1 AND ri.release_id = $2 AND w.deleted_at IS NULL
ORDER BY w.sequence;
