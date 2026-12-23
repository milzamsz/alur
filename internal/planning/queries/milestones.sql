-- name: NextMilestonePosition :one
SELECT (coalesce(max(position), 0) + 1)::int AS position FROM milestones
WHERE workspace_id = $1 AND project_id = $2 AND module_id IS NOT DISTINCT FROM sqlc.narg('module')::uuid;

-- name: InsertMilestone :one
INSERT INTO milestones (id, workspace_id, project_id, module_id, name, description, target_date, position, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: InsertMilestoneItem :exec
-- No ON CONFLICT: a work item that already has a milestone in this scope must fail the whole call.
INSERT INTO milestone_items (workspace_id, project_id, milestone_id, module_id, work_item_id) VALUES ($1, $2, $3, $4, $5);

-- name: ListMilestoneRows :many
-- Project milestones first, then each module by name; inside each, in their order.
SELECT m.id, m.module_id, mo.name AS module_name, m.name, m.description, m.target_date, m.position
FROM milestones m LEFT JOIN modules mo ON mo.workspace_id = m.workspace_id AND mo.project_id = m.project_id AND mo.id = m.module_id
WHERE m.workspace_id = $1 AND m.project_id = $2 AND (sqlc.narg('module')::uuid IS NULL OR m.module_id = sqlc.narg('module')::uuid)
ORDER BY (m.module_id IS NOT NULL), lower(mo.name), m.position;

-- name: MilestoneItemRows :many
-- What each milestone holds, with the state group of each item. Archived items do not count.
SELECT i.milestone_id, w.id AS work_item_id, w.sequence, s.state_group
FROM milestone_items i
JOIN work_items w ON w.workspace_id = i.workspace_id AND w.id = i.work_item_id
JOIN states s ON s.workspace_id = w.workspace_id AND s.id = w.state_id
WHERE i.workspace_id = $1 AND i.project_id = $2 AND w.archived_at IS NULL
ORDER BY w.sequence;

-- name: ItemsBySequence :many
SELECT id, sequence FROM work_items WHERE workspace_id = $1 AND project_id = $2 AND sequence = ANY(sqlc.arg('sequences')::int[]);

-- name: FindModuleByNameOrID :one
SELECT id, name FROM modules
WHERE workspace_id = $1 AND project_id = $2 AND archived_at IS NULL AND (id::text = sqlc.arg('ref')::text OR lower(name) = lower(sqlc.arg('ref')::text));
