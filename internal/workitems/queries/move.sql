-- name: GetWorkItemByID :one
SELECT * FROM work_items WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: GetWorkItemByIDForUpdate :one
SELECT * FROM work_items WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL FOR UPDATE;

-- name: GetAliasTarget :one
SELECT work_item_id FROM work_item_aliases WHERE workspace_id = $1 AND project_id = $2 AND sequence = $3;

-- name: InsertAlias :exec
INSERT INTO work_item_aliases (workspace_id, project_id, sequence, work_item_id) VALUES ($1, $2, $3, $4);

-- name: ListDescendants :many
-- Every sub-item below a work item, at any depth, in the order of their numbers.
WITH RECURSIVE tree AS (
    SELECT w.id, w.sequence FROM work_items w WHERE w.workspace_id = $1 AND w.parent_id = $2
    UNION
    SELECT c.id, c.sequence FROM work_items c JOIN tree t ON c.parent_id = t.id WHERE c.workspace_id = $1
)
SELECT id FROM tree ORDER BY sequence;

-- name: DetachParents :exec
UPDATE work_items SET parent_id = NULL WHERE workspace_id = $1 AND id = ANY($2::uuid[]);

-- name: DetachChildrenOutside :exec
-- Sub-items that stay behind lose their parent.
UPDATE work_items SET parent_id = NULL WHERE workspace_id = $1 AND parent_id = ANY($2::uuid[]) AND id <> ALL($2::uuid[]);

-- name: SetItemParent :exec
UPDATE work_items SET parent_id = $3 WHERE workspace_id = $1 AND id = $2;

-- name: MoveWorkItem :exec
UPDATE work_items
SET project_id = $3, sequence = $4, state_id = $5, completed_at = $6, cycle_id = NULL, updated_at = now()
WHERE workspace_id = $1 AND id = $2;

-- name: ListLabelNamesOfItems :many
SELECT il.work_item_id, l.name
FROM work_item_labels il JOIN labels l ON l.workspace_id = il.workspace_id AND l.project_id = il.project_id AND l.id = il.label_id
WHERE il.workspace_id = $1 AND il.work_item_id = ANY($2::uuid[]);

-- name: DeleteLabelsOfItems :exec
DELETE FROM work_item_labels WHERE workspace_id = $1 AND work_item_id = ANY($2::uuid[]);

-- name: DeleteModuleLinksOfItems :exec
DELETE FROM module_work_items WHERE workspace_id = $1 AND work_item_id = ANY($2::uuid[]);

-- name: FindLabelByName :one
SELECT id FROM labels WHERE workspace_id = $1 AND project_id = $2 AND lower(name) = lower($3);

-- name: AddLabelLink :exec
INSERT INTO work_item_labels (workspace_id, project_id, work_item_id, label_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- name: ListProjectStates :many
SELECT id, state_group, sequence, is_default FROM states WHERE workspace_id = $1 AND project_id = $2 ORDER BY sequence, created_at;

-- name: ListAssigneeIDs :many
SELECT user_id FROM work_item_assignees WHERE workspace_id = $1 AND work_item_id = $2;

-- name: RemoveAssignee :exec
DELETE FROM work_item_assignees WHERE workspace_id = $1 AND work_item_id = $2 AND user_id = $3;

-- name: DeleteMilestoneLinksOfItems :exec
DELETE FROM milestone_items WHERE workspace_id = $1 AND work_item_id = ANY($2::uuid[]);
