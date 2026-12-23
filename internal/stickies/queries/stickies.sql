-- name: List :many
SELECT id, body, color, created_at, updated_at FROM stickies
WHERE workspace_id = $1 AND owner_id = $2
  AND (sqlc.narg('q')::text IS NULL OR body ILIKE '%' || replace(replace(replace(sqlc.narg('q'), '\', '\\'), '%', '\%'), '_', '\_') || '%')
ORDER BY created_at DESC, id DESC;

-- name: Count :one
SELECT count(*)::int FROM stickies WHERE workspace_id = $1 AND owner_id = $2;

-- name: Insert :one
INSERT INTO stickies (id, workspace_id, owner_id, body, color) VALUES ($1, $2, $3, $4, $5)
RETURNING id, body, color, created_at, updated_at;

-- name: Update :one
UPDATE stickies SET body = COALESCE(sqlc.narg('body'), body), color = COALESCE(sqlc.narg('color'), color), updated_at = now()
WHERE workspace_id = @workspace_id AND owner_id = @owner_id AND id = @id
RETURNING id, body, color, created_at, updated_at;

-- name: Delete :execrows
DELETE FROM stickies WHERE workspace_id = $1 AND owner_id = $2 AND id = $3;
