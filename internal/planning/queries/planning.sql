-- name: InsertCycle :one
INSERT INTO cycles (id, workspace_id, project_id, name, description, start_date, end_date, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: ListCycles :many
SELECT * FROM cycles WHERE workspace_id = $1 AND project_id = $2 AND archived_at IS NULL ORDER BY start_date NULLS FIRST, name;

-- name: GetCycle :one
SELECT * FROM cycles WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: UpdateCycle :one
UPDATE cycles SET
    name        = COALESCE(sqlc.narg('name'), name),
    description = COALESCE(sqlc.narg('description'), description),
    start_date  = CASE WHEN @set_dates::boolean THEN sqlc.narg('start_date') ELSE start_date END,
    end_date    = CASE WHEN @set_dates::boolean THEN sqlc.narg('end_date') ELSE end_date END
WHERE workspace_id = @workspace_id AND project_id = @project_id AND id = @id
RETURNING *;

-- name: ArchiveCycle :exec
UPDATE cycles SET archived_at = now() WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: CycleProgress :many
SELECT s.state_group, count(*)::int AS n
FROM work_items w JOIN states s ON s.id = w.state_id
WHERE w.workspace_id = $1 AND w.cycle_id = $2 AND w.archived_at IS NULL
GROUP BY s.state_group;

-- name: SetItemCycle :exec
UPDATE work_items SET cycle_id = $3, updated_at = now() WHERE workspace_id = $1 AND id = $2;

-- name: GetItem :one
SELECT id, project_id, sequence FROM work_items WHERE workspace_id = $1 AND project_id = $2 AND sequence = $3;

-- name: InsertModule :one
INSERT INTO modules (id, workspace_id, project_id, name, description, status, lead_id, start_date, target_date, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING *;

-- name: ListModules :many
SELECT * FROM modules WHERE workspace_id = $1 AND project_id = $2 AND archived_at IS NULL ORDER BY lower(name);

-- name: GetModule :one
SELECT * FROM modules WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: UpdateModule :one
UPDATE modules SET
    name        = COALESCE(sqlc.narg('name'), name),
    description = COALESCE(sqlc.narg('description'), description),
    status      = COALESCE(sqlc.narg('status'), status)
WHERE workspace_id = @workspace_id AND project_id = @project_id AND id = @id
RETURNING *;

-- name: DeleteModule :exec
DELETE FROM modules WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: ListItemModuleIDs :many
SELECT module_id FROM module_work_items WHERE work_item_id = $1;

-- name: AddModuleItem :exec
INSERT INTO module_work_items (workspace_id, project_id, module_id, work_item_id) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: RemoveModuleItem :execrows
DELETE FROM module_work_items WHERE module_id = $1 AND work_item_id = $2;

-- name: ModuleProgress :many
SELECT s.state_group, count(*)::int AS n
FROM module_work_items m JOIN work_items w ON w.id = m.work_item_id JOIN states s ON s.id = w.state_id
WHERE m.workspace_id = $1 AND m.module_id = $2 AND w.archived_at IS NULL
GROUP BY s.state_group;

-- name: CycleScope :many
-- Work items of a cycle by state group, for its report.
SELECT s.state_group, count(*)::int AS n
FROM work_items w JOIN states s ON s.id = w.state_id
WHERE w.workspace_id = $1 AND w.cycle_id = $2 AND w.archived_at IS NULL
GROUP BY s.state_group;

-- name: CurrentCycle :one
-- The cycle that spans today, else the next one to start.
SELECT * FROM cycles
WHERE workspace_id = $1 AND project_id = $2 AND archived_at IS NULL AND start_date IS NOT NULL AND end_date >= current_date
ORDER BY (start_date <= current_date) DESC, start_date LIMIT 1;

-- name: ActiveCycles :many
-- The cycles that span the given day, across projects (the caller passes the ones the person may see).
SELECT * FROM cycles
WHERE workspace_id = $1 AND project_id = ANY(@project_ids::uuid[]) AND archived_at IS NULL
  AND start_date IS NOT NULL AND start_date <= @today::date AND end_date >= @today::date
ORDER BY end_date, name;

-- name: CyclesProgress :many
SELECT w.cycle_id, s.state_group, count(*)::int AS n
FROM work_items w JOIN states s ON s.id = w.state_id
WHERE w.workspace_id = $1 AND w.cycle_id = ANY(@cycle_ids::uuid[]) AND w.archived_at IS NULL
GROUP BY w.cycle_id, s.state_group;

-- name: ProjectCycleProgress :many
-- Work items of every cycle of a project by state group, for listing the cycles with their progress in one go.
SELECT w.cycle_id::uuid AS cycle_id, s.state_group, count(*)::int AS n
FROM work_items w JOIN states s ON s.id = w.state_id
WHERE w.workspace_id = $1 AND w.project_id = $2 AND w.cycle_id IS NOT NULL AND w.archived_at IS NULL
GROUP BY w.cycle_id, s.state_group;

-- name: ProjectModuleProgress :many
-- The same for the modules of a project.
SELECT m.module_id, s.state_group, count(*)::int AS n
FROM module_work_items m JOIN work_items w ON w.id = m.work_item_id JOIN states s ON s.id = w.state_id
WHERE m.workspace_id = $1 AND w.project_id = $2 AND w.archived_at IS NULL
GROUP BY m.module_id, s.state_group;
