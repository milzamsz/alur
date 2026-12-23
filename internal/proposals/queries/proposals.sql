-- name: Insert :one
INSERT INTO plan_proposals (id, workspace_id, project_id, created_by, token_id, title, source_idea, summary, assumptions, payload, base)
VALUES (@id, @workspace_id, @project_id, @created_by, @token_id, @title, @source_idea, @summary, @assumptions, @payload, @base)
RETURNING *;

-- name: Get :one
SELECT pp.*, p.identifier AS project_identifier, p.name AS project_name,
       COALESCE(NULLIF(u.name, ''), u.email::text)::text AS creator_name,
       COALESCE((SELECT COALESCE(NULLIF(d.name, ''), d.email::text) FROM users d WHERE d.id = pp.decided_by), '')::text AS decider_name
FROM plan_proposals pp
JOIN projects p ON p.workspace_id = pp.workspace_id AND p.id = pp.project_id
JOIN users u ON u.id = pp.created_by
WHERE pp.workspace_id = @workspace_id AND pp.id = @id;

-- name: GetForUpdate :one
SELECT * FROM plan_proposals WHERE workspace_id = @workspace_id AND id = @id FOR UPDATE;

-- name: List :many
SELECT pp.id, pp.project_id, pp.title, pp.status, pp.created_at, pp.decided_at,
       jsonb_array_length(pp.payload->'operations')::int AS operations,
       p.identifier AS project_identifier, p.name AS project_name,
       COALESCE(NULLIF(u.name, ''), u.email::text)::text AS creator_name
FROM plan_proposals pp
JOIN projects p ON p.workspace_id = pp.workspace_id AND p.id = pp.project_id
JOIN users u ON u.id = pp.created_by
WHERE pp.workspace_id = @workspace_id AND (sqlc.narg('status')::text IS NULL OR pp.status = sqlc.narg('status'))
ORDER BY pp.created_at DESC, pp.id
LIMIT 300;

-- name: MarkApplied :one
UPDATE plan_proposals SET status = 'applied', result = @result, decided_by = @decided_by, decided_at = now()
WHERE workspace_id = @workspace_id AND id = @id AND status = 'proposed'
RETURNING *;

-- name: MarkRejected :one
UPDATE plan_proposals SET status = 'rejected', decided_by = @decided_by, decided_at = now()
WHERE workspace_id = @workspace_id AND id = @id AND status = 'proposed'
RETURNING *;
