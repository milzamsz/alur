-- name: LastModuleUpdateProgress :one
SELECT progress FROM module_updates WHERE workspace_id = $1 AND module_id = $2 ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: InsertModuleUpdate :one
INSERT INTO module_updates (id, workspace_id, project_id, module_id, author_id, health, body, progress, progress_shown)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: ListModuleUpdates :many
SELECT u.id, u.module_id, m.name AS module_name, u.project_id, u.author_id, u.health, u.body, u.progress, u.progress_shown, u.created_at
FROM module_updates u JOIN modules m ON m.workspace_id = u.workspace_id AND m.project_id = u.project_id AND m.id = u.module_id
WHERE u.workspace_id = $1 AND u.module_id = $2
ORDER BY u.created_at DESC, u.id DESC
LIMIT 100;

-- name: UpdatesFeed :many
-- The newest updates of the workspace in projects the person may see: owners and admins see all, a project role
-- grants access, members see public projects, guests only what they were given.
SELECT u.id, u.module_id, m.name AS module_name, u.project_id, p.identifier AS project_identifier, u.author_id, u.health, u.body, u.progress, u.progress_shown, u.created_at
FROM module_updates u
JOIN modules m ON m.workspace_id = u.workspace_id AND m.project_id = u.project_id AND m.id = u.module_id
JOIN projects p ON p.workspace_id = u.workspace_id AND p.id = u.project_id
LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = @user_id
WHERE u.workspace_id = @workspace_id AND p.archived_at IS NULL
  AND (@role::text IN ('owner', 'admin') OR pm.user_id IS NOT NULL OR (@role::text = 'member' AND p.visibility = 'public'))
ORDER BY u.created_at DESC, u.id DESC
LIMIT 100;
