-- name: NextSequence :one
-- The row lock on the project serializes concurrent creates, so sequences never repeat.
UPDATE projects SET item_sequence = item_sequence + 1
WHERE workspace_id = $1 AND id = $2
RETURNING item_sequence;

-- name: InsertWorkItem :one
INSERT INTO work_items (id, workspace_id, project_id, sequence, title, description, state_id, priority, parent_id, start_date, due_date, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: GetWorkItem :one
SELECT * FROM work_items WHERE workspace_id = $1 AND project_id = $2 AND sequence = $3 AND deleted_at IS NULL;

-- name: GetWorkItemForUpdate :one
SELECT * FROM work_items WHERE workspace_id = $1 AND project_id = $2 AND sequence = $3 AND deleted_at IS NULL FOR UPDATE;

-- name: ListWorkItems :many
SELECT w.* FROM work_items w
WHERE w.workspace_id = @workspace_id AND w.project_id = @project_id
  AND w.archived_at IS NULL
  AND (sqlc.narg('state_id')::uuid IS NULL OR w.state_id = sqlc.narg('state_id'))
  AND (sqlc.narg('priority')::text IS NULL OR w.priority = sqlc.narg('priority'))
  AND (sqlc.narg('assignee')::uuid IS NULL OR EXISTS (
        SELECT 1 FROM work_item_assignees a WHERE a.work_item_id = w.id AND a.user_id = sqlc.narg('assignee')))
  AND (sqlc.narg('cycle_id')::uuid IS NULL OR w.cycle_id = sqlc.narg('cycle_id'))
  AND (sqlc.narg('module_id')::uuid IS NULL OR EXISTS (
        SELECT 1 FROM module_work_items m WHERE m.work_item_id = w.id AND m.module_id = sqlc.narg('module_id')))
  AND (sqlc.narg('search')::text IS NULL OR w.title ILIKE '%' || sqlc.narg('search') || '%')
  -- a cursor: only what comes after the last item the caller has seen
  AND (sqlc.narg('after_sequence')::int IS NULL OR w.sequence < sqlc.narg('after_sequence'))
ORDER BY w.sequence DESC
LIMIT @page_limit OFFSET @page_offset;

-- name: GetStateInProject :one
SELECT id, state_group FROM states WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: GetDefaultState :one
SELECT id, state_group FROM states WHERE workspace_id = $1 AND project_id = $2 AND is_default;

-- name: UpdateWorkItem :one
UPDATE work_items SET
    title        = COALESCE(sqlc.narg('title'), title),
    description  = COALESCE(sqlc.narg('description'), description),
    state_id     = COALESCE(sqlc.narg('state_id'), state_id),
    priority     = COALESCE(sqlc.narg('priority'), priority),
    start_date   = CASE WHEN @set_start::boolean THEN sqlc.narg('start_date') ELSE start_date END,
    due_date     = CASE WHEN @set_due::boolean THEN sqlc.narg('due_date') ELSE due_date END,
    parent_id    = CASE WHEN @set_parent::boolean THEN sqlc.narg('parent_id') ELSE parent_id END,
    completed_at = CASE WHEN @set_completed::boolean THEN sqlc.narg('completed_at') ELSE completed_at END,
    estimate_point_id = CASE WHEN @set_estimate::boolean THEN sqlc.narg('estimate_point_id') ELSE estimate_point_id END,
    type_id      = CASE WHEN @set_type::boolean THEN sqlc.narg('type_id') ELSE type_id END,
    updated_at   = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ClearAssignees :exec
DELETE FROM work_item_assignees WHERE work_item_id = $1;

-- name: AddAssignee :exec
INSERT INTO work_item_assignees (workspace_id, work_item_id, user_id) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: ListAssignees :many
SELECT work_item_id, user_id FROM work_item_assignees WHERE workspace_id = $1 AND work_item_id = ANY($2::uuid[]);

-- name: CanSeeProject :one
-- True when the person could be given work in this project: a workspace owner or admin,
-- anyone with a project role, or a member on a public project.
SELECT EXISTS (
    SELECT 1 FROM workspace_members m
    JOIN projects p ON p.workspace_id = m.workspace_id AND p.id = @project_id
    LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = m.user_id
    WHERE m.workspace_id = @workspace_id AND m.user_id = @user_id
      AND (m.role IN ('owner', 'admin') OR pm.user_id IS NOT NULL OR (m.role = 'member' AND p.visibility = 'public'))
)::boolean AS ok;

-- name: ListMyWork :many
-- What is assigned to the caller and not finished, in the projects the caller may see (the caller passes
-- their ids: who may see which project is decided in one place, the projects module). Soonest due first, then
-- the most urgent.
SELECT w.id, w.project_id, w.sequence, w.title, w.priority, w.due_date, st.name AS state_name, st.state_group
FROM work_items w
JOIN states st ON st.id = w.state_id
WHERE w.workspace_id = @workspace_id
  AND w.archived_at IS NULL
  AND w.project_id = ANY(@project_ids::uuid[])
  AND st.state_group NOT IN ('completed', 'cancelled')
  AND EXISTS (SELECT 1 FROM work_item_assignees a WHERE a.work_item_id = w.id AND a.user_id = @user_id)
ORDER BY (w.due_date IS NULL), w.due_date,
         CASE w.priority WHEN 'urgent' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 ELSE 4 END,
         w.updated_at DESC
LIMIT 200;
