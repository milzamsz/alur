-- name: ProjectEstimate :one
SELECT kind FROM project_estimates WHERE workspace_id = $1 AND project_id = $2;

-- name: UpsertProjectEstimate :exec
INSERT INTO project_estimates (project_id, workspace_id, kind) VALUES ($1, $2, $3)
ON CONFLICT (project_id) DO UPDATE SET kind = EXCLUDED.kind;

-- name: DeleteProjectEstimate :exec
DELETE FROM project_estimates WHERE workspace_id = $1 AND project_id = $2;

-- name: ListEstimatePoints :many
SELECT id, label, value, position FROM estimate_points WHERE workspace_id = $1 AND project_id = $2 ORDER BY position, id;

-- name: DeleteEstimatePoints :exec
DELETE FROM estimate_points WHERE workspace_id = $1 AND project_id = $2;

-- name: InsertEstimatePoint :exec
INSERT INTO estimate_points (id, workspace_id, project_id, label, value, position) VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetEstimatePoint :one
SELECT id, label, value FROM estimate_points WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: SetItemEstimate :exec
UPDATE work_items SET estimate_point_id = $3, updated_at = now() WHERE workspace_id = $1 AND id = $2;

-- name: OverviewEstimate :one
-- The points of the open and of the finished work of a project; items with no size count nothing.
SELECT
  COALESCE(sum(e.value) FILTER (WHERE s.state_group IN ('backlog', 'unstarted', 'started')), 0)::int AS open,
  COALESCE(sum(e.value) FILTER (WHERE s.state_group = 'completed'), 0)::int AS done,
  count(*) FILTER (WHERE e.id IS NULL AND s.state_group IN ('backlog', 'unstarted', 'started'))::int AS unsized
FROM work_items w
JOIN states s ON s.id = w.state_id
LEFT JOIN estimate_points e ON e.id = w.estimate_point_id
WHERE w.workspace_id = $1 AND w.project_id = $2 AND w.archived_at IS NULL;
