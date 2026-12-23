-- name: OverviewStates :many
SELECT s.id, s.name, s.state_group, s.color, count(w.id)::int AS items
FROM states s
LEFT JOIN work_items w ON w.workspace_id = s.workspace_id AND w.state_id = s.id AND w.archived_at IS NULL
WHERE s.workspace_id = $1 AND s.project_id = $2
GROUP BY s.id, s.name, s.state_group, s.color, s.sequence
ORDER BY s.sequence, s.name;

-- name: OverviewPriorities :many
SELECT w.priority, count(*)::int AS items
FROM work_items w JOIN states s ON s.id = w.state_id
WHERE w.workspace_id = $1 AND w.project_id = $2 AND w.archived_at IS NULL AND s.state_group IN ('backlog', 'unstarted', 'started')
GROUP BY w.priority;

-- name: OverviewDates :one
SELECT
  count(*) FILTER (WHERE s.state_group IN ('backlog', 'unstarted', 'started'))::int AS open,
  count(*) FILTER (WHERE s.state_group = 'completed')::int AS done,
  count(*) FILTER (WHERE s.state_group IN ('backlog', 'unstarted', 'started') AND w.due_date < CURRENT_DATE)::int AS overdue,
  count(*) FILTER (WHERE s.state_group IN ('backlog', 'unstarted', 'started') AND w.due_date >= CURRENT_DATE AND w.due_date < CURRENT_DATE + 7)::int AS due_soon,
  count(*) FILTER (WHERE s.state_group IN ('backlog', 'unstarted', 'started') AND NOT EXISTS (SELECT 1 FROM work_item_assignees a WHERE a.work_item_id = w.id))::int AS unassigned
FROM work_items w JOIN states s ON s.id = w.state_id
WHERE w.workspace_id = $1 AND w.project_id = $2 AND w.archived_at IS NULL;

-- name: OverviewPeople :many
SELECT u.id, COALESCE(NULLIF(u.name, ''), u.email::text)::text AS label, count(*)::int AS open
FROM work_item_assignees a
JOIN work_items w ON w.id = a.work_item_id
JOIN states s ON s.id = w.state_id
JOIN users u ON u.id = a.user_id
WHERE w.workspace_id = $1 AND w.project_id = $2 AND w.archived_at IS NULL AND s.state_group IN ('backlog', 'unstarted', 'started')
GROUP BY u.id, u.name, u.email
ORDER BY count(*) DESC, 2
LIMIT 10;
