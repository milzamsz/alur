-- name: GetSettings :one
SELECT * FROM intake_settings WHERE workspace_id = $1 AND project_id = $2;

-- name: SetSettings :one
INSERT INTO intake_settings (project_id, workspace_id, token, public_enabled) VALUES ($1, $2, $3, $4)
ON CONFLICT (project_id) DO UPDATE SET public_enabled = EXCLUDED.public_enabled, token = CASE WHEN $5::bool THEN EXCLUDED.token ELSE intake_settings.token END
RETURNING *;

-- name: ByToken :one
SELECT s.project_id, s.workspace_id, s.public_enabled, p.name AS project_name, p.features, w.name AS workspace_name
FROM intake_settings s JOIN projects p ON p.id = s.project_id JOIN workspaces w ON w.id = s.workspace_id
WHERE s.token = $1 AND p.archived_at IS NULL;

-- name: Insert :one
INSERT INTO intake_requests (id, workspace_id, project_id, title, description, requester_name, requester_email, source)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: CountPending :one
SELECT count(*)::int FROM intake_requests WHERE project_id = $1 AND status = 'pending';

-- name: List :many
-- view: pending (waiting, not put aside), snoozed (put aside for now) or closed (decided).
SELECT * FROM intake_requests
WHERE workspace_id = $1 AND project_id = $2 AND (
    ($3::text = 'pending' AND status = 'pending' AND (snoozed_until IS NULL OR snoozed_until <= now()))
 OR ($3::text = 'snoozed' AND status = 'pending' AND snoozed_until > now())
 OR ($3::text = 'closed' AND status <> 'pending'))
ORDER BY created_at DESC, id
LIMIT 200;

-- name: Get :one
SELECT * FROM intake_requests WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: Decide :one
UPDATE intake_requests SET status = $4, work_item_id = $5, decided_by = $6, decided_at = now(), decision_note = $7, snoozed_until = NULL
WHERE workspace_id = $1 AND project_id = $2 AND id = $3 AND status = 'pending'
RETURNING *;

-- name: Snooze :one
UPDATE intake_requests SET snoozed_until = $4 WHERE workspace_id = $1 AND project_id = $2 AND id = $3 AND status = 'pending' RETURNING *;

-- name: SetWorkItem :exec
UPDATE intake_requests SET work_item_id = $4 WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: Reopen :exec
UPDATE intake_requests SET status = 'pending', work_item_id = NULL, decided_by = NULL, decided_at = NULL, decision_note = '' WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: Identifier :one
SELECT p.identifier, w.sequence FROM work_items w JOIN projects p ON p.id = w.project_id WHERE w.id = $1;
