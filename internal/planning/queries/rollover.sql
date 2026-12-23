-- name: GetCycleSettings :one
SELECT auto_rollover FROM cycle_settings WHERE workspace_id = $1 AND project_id = $2;

-- name: SetCycleSettings :exec
INSERT INTO cycle_settings (workspace_id, project_id, auto_rollover) VALUES ($1, $2, $3)
ON CONFLICT (project_id) DO UPDATE SET auto_rollover = EXCLUDED.auto_rollover, updated_at = now();

-- name: MoveUnfinished :many
-- Work items of a cycle that are neither completed nor cancelled go to another cycle of the same project.
UPDATE work_items w SET cycle_id = @to_cycle
FROM states s
WHERE s.id = w.state_id AND s.state_group IN ('backlog', 'unstarted', 'started')
  AND w.workspace_id = @workspace_id AND w.project_id = @project_id AND w.cycle_id = @from_cycle
  AND w.archived_at IS NULL AND w.deleted_at IS NULL
RETURNING w.id;

-- name: DueRollovers :many
-- A cycle that has ended, in a project that rolls over, with unfinished work and a cycle that comes after it.
SELECT c.workspace_id, c.project_id, c.id AS from_id, c.name AS from_name, nx.id AS to_id, nx.name AS to_name
FROM cycles c
JOIN cycle_settings cs ON cs.project_id = c.project_id AND cs.auto_rollover
JOIN LATERAL (
    SELECT n.id, n.name FROM cycles n
    WHERE n.project_id = c.project_id AND n.archived_at IS NULL AND n.start_date > c.start_date AND n.end_date >= @today::date
    ORDER BY n.start_date, n.id LIMIT 1
) nx ON true
WHERE c.archived_at IS NULL AND c.end_date < @today::date
  AND EXISTS (
    SELECT 1 FROM work_items w JOIN states s ON s.id = w.state_id
    WHERE w.cycle_id = c.id AND w.archived_at IS NULL AND w.deleted_at IS NULL AND s.state_group IN ('backlog', 'unstarted', 'started'));
