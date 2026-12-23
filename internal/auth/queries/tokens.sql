-- name: InsertToken :one
INSERT INTO api_tokens (id, user_id, workspace_id, name, token_hash, scope, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, name, scope, expires_at, created_at;

-- name: GetTokenAuth :one
SELECT t.id AS token_id, t.scope, t.workspace_id, w.slug AS workspace_slug,
       u.id AS user_id, u.email, u.name, u.disabled_at
FROM api_tokens t
JOIN users u ON u.id = t.user_id
JOIN workspaces w ON w.id = t.workspace_id
WHERE t.token_hash = $1 AND t.revoked_at IS NULL AND (t.expires_at IS NULL OR t.expires_at > now());

-- name: TouchToken :exec
UPDATE api_tokens SET last_used_at = now() WHERE id = $1;

-- name: ListTokens :many
SELECT t.id, t.name, t.scope, t.expires_at, t.last_used_at, t.created_at, w.slug AS workspace_slug
FROM api_tokens t JOIN workspaces w ON w.id = t.workspace_id
WHERE t.user_id = $1 AND t.revoked_at IS NULL ORDER BY t.created_at DESC;

-- name: RevokeToken :one
UPDATE api_tokens SET revoked_at = now() WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
RETURNING workspace_id, name;
