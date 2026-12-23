-- name: InsertWorkspaceView :one
INSERT INTO workspace_views (id, workspace_id, name, layout, filters, visibility, owner_id)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: ListWorkspaceViews :many
-- Shared views, and the person's own private ones.
SELECT * FROM workspace_views WHERE workspace_id = $1 AND (visibility = 'shared' OR owner_id = $2) ORDER BY lower(name);

-- name: GetWorkspaceView :one
SELECT * FROM workspace_views WHERE workspace_id = $1 AND id = $2 AND (visibility = 'shared' OR owner_id = $3);

-- name: UpdateWorkspaceView :one
UPDATE workspace_views SET
    name       = COALESCE(sqlc.narg('name'), name),
    layout     = COALESCE(sqlc.narg('layout'), layout),
    filters    = COALESCE(sqlc.narg('filters')::jsonb, filters),
    visibility = COALESCE(sqlc.narg('visibility'), visibility),
    updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: DeleteWorkspaceView :exec
DELETE FROM workspace_views WHERE workspace_id = $1 AND id = $2;
