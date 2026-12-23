-- name: ListCriteria :many
SELECT * FROM work_item_criteria WHERE workspace_id = $1 AND work_item_id = $2 ORDER BY position, created_at, id;

-- name: CountCriteriaOf :one
SELECT count(*)::int FROM work_item_criteria WHERE workspace_id = $1 AND work_item_id = $2;

-- name: InsertCriterion :one
INSERT INTO work_item_criteria (id, workspace_id, work_item_id, text, position, created_by)
VALUES ($1, $2, $3, $4, (SELECT COALESCE(max(position) + 1, 0) FROM work_item_criteria WHERE work_item_id = $3), $5)
RETURNING *;

-- name: GetCriterionForUpdate :one
SELECT * FROM work_item_criteria WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3 FOR UPDATE;

-- name: UpdateCriterion :one
UPDATE work_item_criteria SET
    text       = COALESCE(sqlc.narg('text'), text),
    done       = COALESCE(sqlc.narg('done'), done),
    done_by    = CASE WHEN sqlc.narg('done')::boolean IS NULL THEN done_by WHEN sqlc.narg('done')::boolean THEN @actor::uuid ELSE NULL END,
    done_at    = CASE WHEN sqlc.narg('done')::boolean IS NULL THEN done_at WHEN sqlc.narg('done')::boolean THEN now() ELSE NULL END,
    updated_at = now()
WHERE workspace_id = @workspace_id AND work_item_id = @work_item_id AND id = @id
RETURNING *;

-- name: DeleteCriterion :execrows
DELETE FROM work_item_criteria WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3;

-- name: SetCriterionPosition :exec
UPDATE work_item_criteria SET position = $4, updated_at = now() WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3;

-- name: CountCriteriaByItems :many
-- Progress of the acceptance criteria of the given work items, one row per item that has any, for all of them at once.
-- Only items of the given projects (the ones the caller may see) are counted.
SELECT c.work_item_id AS work_item_id,
       count(*)::int AS total,
       (count(*) FILTER (WHERE c.done))::int AS done
FROM work_item_criteria c
JOIN work_items w ON w.workspace_id = c.workspace_id AND w.id = c.work_item_id
WHERE c.workspace_id = @workspace_id
  AND c.work_item_id = ANY(@item_ids::uuid[])
  AND w.project_id = ANY(@project_ids::uuid[])
GROUP BY c.work_item_id;
