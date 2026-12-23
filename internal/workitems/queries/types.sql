-- name: ListTypes :many
SELECT * FROM work_item_types WHERE workspace_id = $1 AND project_id = $2 ORDER BY position, lower(name), id;

-- name: CountTypes :one
SELECT count(*)::int FROM work_item_types WHERE workspace_id = $1 AND project_id = $2;

-- name: InsertType :one
INSERT INTO work_item_types (id, workspace_id, project_id, name, icon, position)
VALUES ($1, $2, $3, $4, $5, (SELECT count(*) FROM work_item_types WHERE project_id = $3)) RETURNING *;

-- name: UpdateType :one
UPDATE work_item_types SET name = COALESCE(sqlc.narg('name'), name), icon = COALESCE(sqlc.narg('icon'), icon)
WHERE workspace_id = @workspace_id AND project_id = @project_id AND id = @id RETURNING *;

-- name: DeleteType :execrows
DELETE FROM work_item_types WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: GetType :one
SELECT * FROM work_item_types WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: SetItemType :exec
UPDATE work_items SET type_id = $3, updated_at = now() WHERE workspace_id = $1 AND id = $2;
