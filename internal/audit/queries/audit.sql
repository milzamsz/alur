-- name: Insert :exec
INSERT INTO audit_log (id, workspace_id, actor_id, action, target_type, target_id, detail)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: List :many
SELECT a.id, a.actor_id, u.email AS actor_email, a.action, a.target_type, a.target_id, a.detail, a.created_at
FROM audit_log a LEFT JOIN users u ON u.id = a.actor_id
WHERE a.workspace_id = @workspace_id AND (sqlc.narg('action')::text IS NULL OR a.action = sqlc.narg('action'))
  -- a cursor: only what is older than the last entry the caller has seen
  AND (sqlc.narg('after_at')::timestamptz IS NULL OR (a.created_at, a.id) < (sqlc.narg('after_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY a.created_at DESC, a.id DESC
LIMIT @page_limit;

-- name: InsertOperator :exec
INSERT INTO operator_audit (id, actor_id, action, detail) VALUES ($1, $2, $3, $4);

-- name: CountOperator :one
SELECT COUNT(*)::int FROM operator_audit WHERE action = $1;
