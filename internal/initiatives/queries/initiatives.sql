-- name: Insert :one
INSERT INTO initiatives (id, workspace_id, name, description, status, target_date, lead_id, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: List :many
SELECT * FROM initiatives WHERE workspace_id = $1 ORDER BY created_at DESC, id;

-- name: Get :one
SELECT * FROM initiatives WHERE workspace_id = $1 AND id = $2;

-- name: Update :one
UPDATE initiatives SET
    name        = COALESCE(sqlc.narg('name'), name),
    description = COALESCE(sqlc.narg('description'), description),
    status      = COALESCE(sqlc.narg('status'), status),
    target_date = CASE WHEN @set_target::bool THEN @target_date ELSE target_date END,
    lead_id     = CASE WHEN @set_lead::bool THEN @lead_id ELSE lead_id END,
    updated_at  = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: Delete :exec
DELETE FROM initiatives WHERE workspace_id = $1 AND id = $2;

-- name: LinkProject :exec
INSERT INTO initiative_projects (initiative_id, project_id, workspace_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: UnlinkProject :exec
DELETE FROM initiative_projects WHERE workspace_id = $1 AND initiative_id = $2 AND project_id = $3;

-- name: LinkedProjects :many
SELECT initiative_id, project_id FROM initiative_projects WHERE workspace_id = $1;

-- name: Progress :many
-- Work items of the given projects by state group; archived and deleted ones do not count.
SELECT w.project_id, s.state_group, count(*)::int AS n
FROM initiative_projects ip
JOIN work_items w ON w.project_id = ip.project_id AND w.workspace_id = ip.workspace_id
JOIN states s ON s.id = w.state_id
WHERE ip.workspace_id = $1 AND ip.initiative_id = $2 AND ip.project_id = ANY($3::uuid[])
  AND w.archived_at IS NULL AND w.deleted_at IS NULL
GROUP BY w.project_id, s.state_group;

-- name: InsertUpdate :one
INSERT INTO initiative_updates (id, initiative_id, workspace_id, author_id, health, body)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: ListUpdates :many
SELECT * FROM initiative_updates WHERE workspace_id = $1 AND initiative_id = $2 ORDER BY created_at DESC, id LIMIT 100;
