-- name: InsertWorklog :one
INSERT INTO worklogs (id, workspace_id, work_item_id, user_id, minutes, worked_on, note) VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, user_id, minutes, worked_on, note, created_at;

-- name: ListWorklogs :many
SELECT l.id, l.user_id, COALESCE(NULLIF(u.name, ''), u.email::text)::text AS person, l.minutes, l.worked_on, l.note, l.created_at
FROM worklogs l JOIN users u ON u.id = l.user_id
WHERE l.workspace_id = $1 AND l.work_item_id = $2
ORDER BY l.worked_on DESC, l.created_at DESC, l.id
LIMIT 200;

-- name: GetWorklog :one
SELECT id, user_id FROM worklogs WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3;

-- name: DeleteWorklog :exec
DELETE FROM worklogs WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3;

-- name: TimeByPerson :many
-- Minutes logged on a project's work items between two days (inclusive), per person, the most first.
SELECT l.user_id, COALESCE(NULLIF(u.name, ''), u.email::text)::text AS person, sum(l.minutes)::int AS minutes
FROM worklogs l
JOIN work_items w ON w.workspace_id = l.workspace_id AND w.id = l.work_item_id
JOIN users u ON u.id = l.user_id
WHERE l.workspace_id = @workspace_id AND w.project_id = @project_id AND w.deleted_at IS NULL
  AND l.worked_on >= @from_day::date AND l.worked_on <= @to_day::date
GROUP BY l.user_id, u.name, u.email
ORDER BY sum(l.minutes) DESC, 2;
