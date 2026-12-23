-- name: Insert :one
INSERT INTO dashboards (id, workspace_id, name, visibility, owner_id) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: List :many
-- Shared dashboards and the person's own private ones, with how many widgets each has.
SELECT d.*, (SELECT count(*) FROM dashboard_widgets w WHERE w.dashboard_id = d.id)::int AS widgets
FROM dashboards d
WHERE d.workspace_id = $1 AND (d.visibility = 'shared' OR d.owner_id = $2)
ORDER BY lower(d.name), d.id;

-- name: Get :one
SELECT * FROM dashboards WHERE workspace_id = $1 AND id = $2 AND (visibility = 'shared' OR owner_id = $3);

-- name: Update :one
UPDATE dashboards SET
    name       = COALESCE(sqlc.narg('name'), name),
    visibility = COALESCE(sqlc.narg('visibility'), visibility),
    updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: Delete :exec
DELETE FROM dashboards WHERE workspace_id = $1 AND id = $2;

-- name: Widgets :many
SELECT * FROM dashboard_widgets WHERE workspace_id = $1 AND dashboard_id = $2 ORDER BY position, created_at, id;

-- name: CountWidgets :one
SELECT count(*)::int FROM dashboard_widgets WHERE workspace_id = $1 AND dashboard_id = $2;

-- name: InsertWidget :one
INSERT INTO dashboard_widgets (id, dashboard_id, workspace_id, title, chart, query, position)
VALUES ($1, $2, $3, $4, $5, $6, (SELECT COALESCE(max(position) + 1, 0) FROM dashboard_widgets WHERE dashboard_id = $2)) RETURNING *;

-- name: GetWidget :one
SELECT * FROM dashboard_widgets WHERE workspace_id = $1 AND dashboard_id = $2 AND id = $3;

-- name: UpdateWidget :one
UPDATE dashboard_widgets SET
    title    = COALESCE(sqlc.narg('title'), title),
    chart    = COALESCE(sqlc.narg('chart'), chart),
    query    = COALESCE(sqlc.narg('query')::jsonb, query),
    position = COALESCE(sqlc.narg('position')::int, position)
WHERE workspace_id = @workspace_id AND dashboard_id = @dashboard_id AND id = @id
RETURNING *;

-- name: DeleteWidget :exec
DELETE FROM dashboard_widgets WHERE workspace_id = $1 AND dashboard_id = $2 AND id = $3;
