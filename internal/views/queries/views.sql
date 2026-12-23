-- name: Insert :one
INSERT INTO views (id, workspace_id, project_id, name, layout, filters, visibility, owner_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: List :many
-- Shared views, and the person's own private ones.
SELECT * FROM views
WHERE workspace_id = $1 AND project_id = $2 AND (visibility = 'shared' OR owner_id = $3)
ORDER BY lower(name);

-- name: Get :one
SELECT * FROM views WHERE workspace_id = $1 AND project_id = $2 AND id = $3 AND (visibility = 'shared' OR owner_id = $4);

-- name: Update :one
UPDATE views SET
    name       = COALESCE(sqlc.narg('name'), name),
    layout     = COALESCE(sqlc.narg('layout'), layout),
    filters    = COALESCE(sqlc.narg('filters')::jsonb, filters),
    visibility = COALESCE(sqlc.narg('visibility'), visibility),
    updated_at = now()
WHERE workspace_id = @workspace_id AND project_id = @project_id AND id = @id
RETURNING *;

-- name: Delete :exec
DELETE FROM views WHERE workspace_id = $1 AND project_id = $2 AND id = $3;
