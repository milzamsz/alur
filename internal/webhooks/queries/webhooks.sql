-- name: Insert :one
INSERT INTO webhooks (id, workspace_id, url, secret, events, created_by, format) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: List :many
SELECT * FROM webhooks WHERE workspace_id = $1 ORDER BY created_at, id;

-- name: Get :one
SELECT * FROM webhooks WHERE workspace_id = $1 AND id = $2;

-- name: Update :one
UPDATE webhooks SET
    url    = COALESCE(sqlc.narg('url'), url),
    events = COALESCE(sqlc.narg('events')::text[], events),
    active = COALESCE(sqlc.narg('active'), active),
    format = COALESCE(sqlc.narg('format'), format)
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: Delete :exec
DELETE FROM webhooks WHERE workspace_id = $1 AND id = $2;

-- name: ForEvent :many
-- Active webhooks of a workspace that want this kind of event; none chosen means all.
SELECT * FROM webhooks WHERE workspace_id = $1 AND active AND (cardinality(events) = 0 OR $2::text = ANY(events));

-- name: RecordDelivery :exec
INSERT INTO webhook_deliveries (id, webhook_id, workspace_id, event_type, status_code, ok, error, duration_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: TrimDeliveries :exec
DELETE FROM webhook_deliveries x WHERE x.webhook_id = $1 AND x.id NOT IN (SELECT d.id FROM webhook_deliveries d WHERE d.webhook_id = $1 ORDER BY d.created_at DESC, d.id LIMIT 50);

-- name: Deliveries :many
SELECT * FROM webhook_deliveries WHERE workspace_id = $1 AND webhook_id = $2 ORDER BY created_at DESC, id LIMIT 50;

-- name: ItemTitle :one
SELECT (p.identifier || '-' || w.sequence::text)::text AS key, w.title FROM work_items w JOIN projects p ON p.id = w.project_id WHERE w.workspace_id = $1 AND w.id = $2;

-- name: WorkspaceName :one
SELECT name FROM workspaces WHERE id = $1;
