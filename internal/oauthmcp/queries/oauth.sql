-- name: InsertClient :exec
INSERT INTO oauth_clients (client_id, name, redirect_uris) VALUES ($1, $2, $3);

-- name: GetClient :one
SELECT client_id, name, redirect_uris FROM oauth_clients WHERE client_id = $1;

-- name: InsertCode :exec
INSERT INTO oauth_codes (code_hash, client_id, user_id, workspace_id, scope, redirect_uri, challenge, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ClaimCode :one
-- A code works once, within ten minutes, for the client it was issued to.
UPDATE oauth_codes SET used_at = now()
WHERE code_hash = $1 AND client_id = $2 AND used_at IS NULL AND expires_at > now()
RETURNING user_id, workspace_id, scope, redirect_uri, challenge;

-- name: InsertRefresh :exec
INSERT INTO oauth_refresh_tokens (token_hash, client_id, user_id, workspace_id, scope, expires_at) VALUES ($1, $2, $3, $4, $5, $6);

-- name: ClaimRefresh :one
-- A refresh token works once: using it hands out the next one.
UPDATE oauth_refresh_tokens SET used_at = now()
WHERE token_hash = $1 AND client_id = $2 AND used_at IS NULL AND revoked_at IS NULL AND expires_at > now()
RETURNING user_id, workspace_id, scope;

-- name: WorkspaceSlugIfMember :one
SELECT w.slug FROM workspaces w JOIN workspace_members m ON m.workspace_id = w.id WHERE w.id = $1 AND m.user_id = $2;

-- name: WorkspacesOf :many
SELECT w.slug, w.name FROM workspaces w JOIN workspace_members m ON m.workspace_id = w.id WHERE m.user_id = $1 ORDER BY w.name;

-- name: SlugIfMember :one
SELECT w.id, w.slug FROM workspaces w JOIN workspace_members m ON m.workspace_id = w.id WHERE w.slug = $1 AND m.user_id = $2;
