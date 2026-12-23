-- name: CreateWorkspace :one
INSERT INTO workspaces (id, slug, name, created_by) VALUES ($1, $2, $3, $4)
RETURNING id, slug, name, created_by, created_at;

-- name: AddWorkspaceMember :exec
INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)
ON CONFLICT (workspace_id, user_id) DO UPDATE SET role = EXCLUDED.role;

-- name: GetMembership :one
SELECT w.id AS workspace_id, w.slug, w.name, m.role
FROM workspaces w
JOIN workspace_members m ON m.workspace_id = w.id
WHERE w.slug = $1 AND m.user_id = $2;

-- name: ListWorkspacesForUser :many
SELECT w.id, w.slug, w.name, m.role, w.logo_emoji, w.logo_color
FROM workspaces w
JOIN workspace_members m ON m.workspace_id = w.id
WHERE m.user_id = $1
ORDER BY w.name;

-- name: ListMembers :many
SELECT m.user_id, u.email, u.name, m.role, m.created_at
FROM workspace_members m JOIN users u ON u.id = m.user_id
WHERE m.workspace_id = $1 ORDER BY lower(u.email);

-- name: GetMemberRole :one
SELECT role FROM workspace_members WHERE workspace_id = $1 AND user_id = $2;

-- name: SetMemberRole :exec
UPDATE workspace_members SET role = $3 WHERE workspace_id = $1 AND user_id = $2;

-- name: RemoveMember :execrows
DELETE FROM workspace_members WHERE workspace_id = $1 AND user_id = $2;

-- name: CountOwners :one
SELECT count(*)::int FROM workspace_members WHERE workspace_id = $1 AND role = 'owner';

-- name: RemoveProjectGrants :exec
DELETE FROM project_members WHERE workspace_id = $1 AND user_id = $2;

-- name: IsMemberEmail :one
SELECT EXISTS (SELECT 1 FROM workspace_members m JOIN users u ON u.id = m.user_id WHERE m.workspace_id = $1 AND u.email = $2)::boolean AS member;

-- name: RevokePendingInvitation :exec
UPDATE workspace_invitations SET revoked_at = now() WHERE workspace_id = $1 AND email = $2 AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: InsertInvitation :one
INSERT INTO workspace_invitations (id, workspace_id, email, role, grants, token_hash, invited_by, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id, email, role, expires_at, created_at;

-- name: ListInvitations :many
SELECT id, email, role, grants, expires_at, created_at FROM workspace_invitations
WHERE workspace_id = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now() ORDER BY created_at DESC;

-- name: RevokeInvitation :execrows
UPDATE workspace_invitations SET revoked_at = now() WHERE workspace_id = $1 AND id = $2 AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: ClaimInvitation :one
-- Marks a live invitation accepted, once, and returns what it gave.
UPDATE workspace_invitations SET accepted_at = now()
WHERE token_hash = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now()
RETURNING workspace_id, email, role, grants;

-- name: InviterDetails :one
SELECT w.name AS workspace_name, u.email AS inviter_email FROM workspaces w, users u WHERE w.id = $1 AND u.id = $2;

-- name: RevokeUserTokens :exec
-- A person who leaves a workspace must not keep API access to it.
UPDATE api_tokens SET revoked_at = now() WHERE workspace_id = $1 AND user_id = $2 AND revoked_at IS NULL;
