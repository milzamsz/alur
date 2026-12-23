-- name: ListTemplates :many
SELECT * FROM work_item_templates WHERE workspace_id = $1 AND project_id = $2 ORDER BY lower(name), id;

-- name: CountTemplates :one
SELECT count(*)::int FROM work_item_templates WHERE workspace_id = $1 AND project_id = $2;

-- name: InsertTemplate :one
INSERT INTO work_item_templates (id, workspace_id, project_id, name, title, description, priority, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: UpdateTemplate :one
UPDATE work_item_templates SET
    name        = COALESCE(sqlc.narg('name'), name),
    title       = COALESCE(sqlc.narg('title'), title),
    description = COALESCE(sqlc.narg('description'), description),
    priority    = COALESCE(sqlc.narg('priority'), priority),
    updated_at  = now()
WHERE workspace_id = @workspace_id AND project_id = @project_id AND id = @id
RETURNING *;

-- name: DeleteTemplate :execrows
DELETE FROM work_item_templates WHERE workspace_id = $1 AND project_id = $2 AND id = $3;
