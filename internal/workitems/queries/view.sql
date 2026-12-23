-- name: ListWorkItemsView :many
-- Work items of the projects the caller passes (the ones they may see: who may see which project is decided in
-- one place, the projects module), with the state and project of each. One statement serves every reader of the
-- enriched shape, so a filter means the same thing in all of them. Every list filter matches any of its values.
-- The order is total, so a page is the same whenever it is asked for: project name, project id, newest sequence.
-- total is the number of rows before limit and offset.
SELECT w.id, w.project_id, w.sequence, w.title, w.description, w.state_id, w.cycle_id, w.priority, w.parent_id,
       w.start_date, w.due_date, w.created_by, w.created_at, w.updated_at, w.completed_at, w.archived_at,
       w.estimate_point_id, w.type_id,
       s.name AS state_name, s.state_group,
       p.identifier AS project_identifier, p.name AS project_name,
       (count(*) OVER ())::int AS total
FROM work_items w
JOIN states s ON s.workspace_id = w.workspace_id AND s.id = w.state_id
JOIN projects p ON p.workspace_id = w.workspace_id AND p.id = w.project_id
WHERE w.workspace_id = @workspace_id
  AND w.project_id = ANY(@project_ids::uuid[])
  AND w.deleted_at IS NULL
  AND (@include_archived::boolean OR w.archived_at IS NULL)
  AND (cardinality(@ids::uuid[]) = 0 OR w.id = ANY(@ids::uuid[]))
  AND (cardinality(@state_groups::text[]) = 0 OR s.state_group = ANY(@state_groups::text[]))
  AND (cardinality(@priorities::text[]) = 0 OR w.priority = ANY(@priorities::text[]))
  AND (sqlc.narg('assignee')::uuid IS NULL OR EXISTS (
        SELECT 1 FROM work_item_assignees a WHERE a.work_item_id = w.id AND a.user_id = sqlc.narg('assignee')))
  AND (sqlc.narg('cycle_id')::uuid IS NULL OR w.cycle_id = sqlc.narg('cycle_id'))
  AND (sqlc.narg('module_id')::uuid IS NULL OR EXISTS (
        SELECT 1 FROM module_work_items m WHERE m.work_item_id = w.id AND m.module_id = sqlc.narg('module_id')))
  AND (sqlc.narg('parent_id')::uuid IS NULL OR w.parent_id = sqlc.narg('parent_id'))
  AND (@search::text = '' OR strpos(lower(w.title), lower(@search)) > 0 OR strpos(lower(w.description), lower(@search)) > 0)
ORDER BY p.name, p.id, w.sequence DESC
LIMIT @page_limit OFFSET @page_offset;

-- name: CountWorkItemsByState :many
-- How many work items each of the given projects has in each state group. Archived and deleted items count nowhere.
SELECT w.project_id, s.state_group, count(*)::int AS n
FROM work_items w
JOIN states s ON s.workspace_id = w.workspace_id AND s.id = w.state_id
WHERE w.workspace_id = @workspace_id AND w.project_id = ANY(@project_ids::uuid[])
  AND w.archived_at IS NULL AND w.deleted_at IS NULL
GROUP BY w.project_id, s.state_group;


-- name: ListAssignableMembers :many
-- The people who could be given work in a project: the same rule as CanSeeProject, for everyone at once.
SELECT m.user_id, u.email, u.name, m.role
FROM workspace_members m
JOIN users u ON u.id = m.user_id
JOIN projects p ON p.workspace_id = m.workspace_id AND p.id = @project_id
LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = m.user_id
WHERE m.workspace_id = @workspace_id
  AND (m.role IN ('owner', 'admin') OR pm.user_id IS NOT NULL OR (m.role = 'member' AND p.visibility = 'public'))
ORDER BY lower(u.email);

-- name: ResolveCycleRef :one
-- A cycle of the project by id or by name (ignoring case).
SELECT id FROM cycles
WHERE workspace_id = @workspace_id AND project_id = @project_id AND archived_at IS NULL
  AND (id::text = @ref::text OR lower(name) = lower(@ref::text))
ORDER BY (id::text = @ref::text) DESC, created_at LIMIT 1;

-- name: ResolveModuleRef :one
-- A module of the project by id or by name (ignoring case).
SELECT id FROM modules
WHERE workspace_id = @workspace_id AND project_id = @project_id AND archived_at IS NULL
  AND (id::text = @ref::text OR lower(name) = lower(@ref::text))
ORDER BY (id::text = @ref::text) DESC, created_at LIMIT 1;

-- name: CountSubItems :many
-- Child progress of the given parents, one row per parent that has any counted child, for all of them at once.
-- Direct children only. total is the children that are neither cancelled nor archived (nor deleted); done is the
-- ones among them whose state is in the completed group. The parent's own state plays no part. The children are
-- looked for in the given projects only, which are the ones the caller may see.
SELECT w.parent_id AS parent_id,
       count(*)::int AS total,
       (count(*) FILTER (WHERE s.state_group = 'completed'))::int AS done
FROM work_items w
JOIN states s ON s.workspace_id = w.workspace_id AND s.id = w.state_id
WHERE w.workspace_id = @workspace_id
  AND w.project_id = ANY(@project_ids::uuid[])
  AND w.parent_id = ANY(@parent_ids::uuid[])
  AND w.deleted_at IS NULL AND w.archived_at IS NULL
  AND s.state_group <> 'cancelled'
GROUP BY w.parent_id;
