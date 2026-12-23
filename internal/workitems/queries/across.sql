-- name: ListAcross :many
-- Work items of the projects the caller passes (the ones they may see), newest change first.
SELECT w.id, w.sequence, w.title, w.priority, w.due_date, s.name AS state, s.state_group,
       p.identifier AS project, p.name AS project_name, p.id AS project_id,
       COALESCE((SELECT array_agg(a.user_id) FROM work_item_assignees a WHERE a.work_item_id = w.id), '{}')::uuid[] AS assignee_ids
FROM work_items w
JOIN states s ON s.id = w.state_id
JOIN projects p ON p.id = w.project_id
WHERE w.workspace_id = @workspace_id AND w.project_id = ANY(@project_ids::uuid[]) AND w.archived_at IS NULL
  AND (@state_group::text = '' OR s.state_group = @state_group)
  AND (@priority::text = '' OR w.priority = @priority)
  AND (@project::text = '' OR upper(p.identifier) = upper(@project))
  AND (sqlc.narg('assignee')::uuid IS NULL OR EXISTS (SELECT 1 FROM work_item_assignees x WHERE x.work_item_id = w.id AND x.user_id = sqlc.narg('assignee')))
  AND (@q::text = '' OR strpos(lower(w.title), lower(@q)) > 0)
ORDER BY w.updated_at DESC, w.id
LIMIT 200;
