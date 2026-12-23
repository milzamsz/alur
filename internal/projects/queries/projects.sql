-- name: InsertProject :one
INSERT INTO projects (id, workspace_id, identifier, name, description, icon, visibility, lead_id, created_by, cover)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: ResolveProject :one
-- Finds a project by its current identifier or by an old one that was renamed.
SELECT p.* FROM projects p
WHERE p.workspace_id = $1
  AND (p.identifier = upper($2)
       OR p.id = (SELECT a.project_id FROM project_identifier_aliases a
                  WHERE a.workspace_id = $1 AND a.identifier = upper($2)))
LIMIT 1;

-- name: GetProjectByID :one
SELECT * FROM projects WHERE workspace_id = $1 AND id = $2;

-- name: GetProjectRole :one
SELECT role FROM project_members WHERE project_id = $1 AND user_id = $2;

-- name: ListProjects :many
-- Returns only what the caller may see: owners and admins see all, members see
-- public projects and the private ones they belong to, guests see only grants.
SELECT p.*, pm.role AS project_role
FROM projects p
LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = @user_id
WHERE p.workspace_id = @workspace_id
  AND (@include_archived::boolean OR p.archived_at IS NULL)
  AND (
        @workspace_role::text IN ('owner', 'admin')
        OR pm.user_id IS NOT NULL
        OR (@workspace_role::text = 'member' AND p.visibility = 'public')
      )
ORDER BY p.name;

-- name: UpdateProject :one
UPDATE projects SET
    name           = COALESCE(sqlc.narg('name'), name),
    description    = COALESCE(sqlc.narg('description'), description),
    icon           = COALESCE(sqlc.narg('icon'), icon),
    cover          = COALESCE(sqlc.narg('cover'), cover),
    timezone       = COALESCE(sqlc.narg('timezone'), timezone),
    default_layout = COALESCE(sqlc.narg('default_layout'), default_layout),
    visibility     = COALESCE(sqlc.narg('visibility'), visibility),
    lead_id        = CASE WHEN @set_lead::boolean THEN sqlc.narg('lead_id') ELSE lead_id END,
    features       = COALESCE(sqlc.narg('features')::jsonb, features),
    feature_labels = COALESCE(sqlc.narg('feature_labels')::jsonb, feature_labels),
    updated_at     = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetProjectArchived :one
UPDATE projects SET archived_at = CASE WHEN @archived::boolean THEN now() ELSE NULL END, updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ChangeProjectIdentifier :one
UPDATE projects SET identifier = $3, updated_at = now()
WHERE workspace_id = $1 AND id = $2
RETURNING *;

-- name: InsertIdentifierAlias :exec
INSERT INTO project_identifier_aliases (workspace_id, identifier, project_id) VALUES ($1, $2, $3);

-- name: IdentifierTaken :one
-- True when the identifier is a live code or an alias of any project, so a code can never be reused.
SELECT (EXISTS (SELECT 1 FROM projects p WHERE p.workspace_id = @workspace_id AND p.identifier = @identifier)
    OR EXISTS (SELECT 1 FROM project_identifier_aliases a WHERE a.workspace_id = @workspace_id AND a.identifier = @identifier))::boolean AS taken;

-- name: UpsertProjectMember :exec
INSERT INTO project_members (workspace_id, project_id, user_id, role) VALUES ($1, $2, $3, $4)
ON CONFLICT (project_id, user_id) DO UPDATE SET role = EXCLUDED.role;

-- name: InsertState :one
INSERT INTO states (id, workspace_id, project_id, name, state_group, color, sequence, is_default)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: ListStates :many
SELECT * FROM states WHERE workspace_id = $1 AND project_id = $2 ORDER BY sequence, name;

-- name: LockProjectForStateOrder :one
SELECT id FROM projects WHERE workspace_id = $1 AND id = $2 FOR UPDATE;

-- name: LockStatesForStateOrder :many
SELECT * FROM states WHERE workspace_id = $1 AND project_id = $2 ORDER BY id FOR NO KEY UPDATE;

-- name: SetStateSequence :exec
UPDATE states SET sequence = $1 WHERE workspace_id = $2 AND project_id = $3 AND id = $4;

-- name: GetState :one
SELECT * FROM states WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: NextStateSequence :one
SELECT COALESCE(max(sequence), -1) + 1 AS next FROM states WHERE workspace_id = $1 AND project_id = $2;

-- name: UpdateState :one
UPDATE states SET
    name        = COALESCE(sqlc.narg('name'), name),
    color       = COALESCE(sqlc.narg('color'), color),
    state_group = COALESCE(sqlc.narg('state_group'), state_group)
WHERE workspace_id = @workspace_id AND project_id = @project_id AND id = @id
RETURNING *;

-- name: ClearDefaultState :exec
UPDATE states SET is_default = false WHERE workspace_id = $1 AND project_id = $2 AND is_default;

-- name: MakeDefaultState :exec
UPDATE states SET is_default = true WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: DeleteState :exec
DELETE FROM states WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: LeaveProject :execrows
-- A person leaves a project by dropping their own place in it. The last admin cannot: the project would have none.
DELETE FROM project_members pm
WHERE pm.project_id = @project_id AND pm.user_id = @user_id
  AND (pm.role <> 'admin' OR EXISTS (SELECT 1 FROM project_members o WHERE o.project_id = pm.project_id AND o.role = 'admin' AND o.user_id <> pm.user_id));

-- name: IsProjectMember :one
SELECT EXISTS (SELECT 1 FROM project_members WHERE project_id = $1 AND user_id = $2);
