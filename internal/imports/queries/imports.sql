-- name: Insert :one
INSERT INTO imports (id, workspace_id, project_id, format, created, skipped, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: AddItem :exec
INSERT INTO import_items (import_id, sequence) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: List :many
SELECT * FROM imports WHERE workspace_id = $1 AND project_id = $2 ORDER BY created_at DESC, id LIMIT 50;

-- name: Get :one
SELECT * FROM imports WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: Items :many
SELECT sequence FROM import_items WHERE import_id = $1 ORDER BY sequence;

-- name: MarkUndone :exec
UPDATE imports SET status = 'undone' WHERE workspace_id = $1 AND id = $2;

-- name: MemberByEmail :one
SELECT u.id FROM workspace_members m JOIN users u ON u.id = m.user_id WHERE m.workspace_id = $1 AND lower(u.email::text) = lower($2);
