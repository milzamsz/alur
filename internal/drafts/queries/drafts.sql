-- name: List :many
SELECT d.id, d.project_id, p.identifier AS project, d.title, d.description, d.data, d.created_at, d.updated_at
FROM work_item_drafts d LEFT JOIN projects p ON p.id = d.project_id
WHERE d.workspace_id = $1 AND d.owner_id = $2
ORDER BY d.updated_at DESC, d.id DESC;

-- name: Count :one
SELECT count(*)::int FROM work_item_drafts WHERE workspace_id = $1 AND owner_id = $2;

-- name: Insert :one
INSERT INTO work_item_drafts (id, workspace_id, owner_id, project_id, title, description, data)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, project_id, title, description, data, created_at, updated_at;

-- name: Update :one
UPDATE work_item_drafts SET project_id = $4, title = $5, description = $6, data = $7, updated_at = now()
WHERE workspace_id = $1 AND owner_id = $2 AND id = $3
RETURNING id, project_id, title, description, data, created_at, updated_at;

-- name: Delete :execrows
DELETE FROM work_item_drafts WHERE workspace_id = $1 AND owner_id = $2 AND id = $3;
