-- name: Insert :one
INSERT INTO teamspaces (id, workspace_id, name, description, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: List :many
SELECT * FROM teamspaces WHERE workspace_id = $1 ORDER BY lower(name), id;

-- name: Get :one
SELECT * FROM teamspaces WHERE workspace_id = $1 AND id = $2;

-- name: Update :one
UPDATE teamspaces SET
    name        = COALESCE(sqlc.narg('name'), name),
    description = COALESCE(sqlc.narg('description'), description),
    updated_at  = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: Delete :exec
DELETE FROM teamspaces WHERE workspace_id = $1 AND id = $2;

-- name: IsWorkspaceMember :one
SELECT count(*)::int FROM workspace_members WHERE workspace_id = $1 AND user_id = $2;

-- name: AddMember :exec
INSERT INTO teamspace_members (teamspace_id, user_id, workspace_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: RemoveMember :exec
DELETE FROM teamspace_members WHERE workspace_id = $1 AND teamspace_id = $2 AND user_id = $3;

-- name: Members :many
SELECT tm.teamspace_id, tm.user_id, COALESCE(NULLIF(u.name, ''), u.email::text)::text AS person
FROM teamspace_members tm JOIN users u ON u.id = tm.user_id
WHERE tm.workspace_id = $1
ORDER BY 3, tm.user_id;

-- name: AddProject :exec
INSERT INTO teamspace_projects (teamspace_id, project_id, workspace_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: RemoveProject :exec
DELETE FROM teamspace_projects WHERE workspace_id = $1 AND teamspace_id = $2 AND project_id = $3;

-- name: Projects :many
SELECT teamspace_id, project_id FROM teamspace_projects WHERE workspace_id = $1;
