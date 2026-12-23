-- name: GetIntegration :one
SELECT * FROM github_integrations WHERE workspace_id = $1;

-- name: ByToken :one
SELECT * FROM github_integrations WHERE token = $1;

-- name: SetIntegration :one
INSERT INTO github_integrations (workspace_id, token, secret, enabled) VALUES ($1, $2, $3, $4)
ON CONFLICT (workspace_id) DO UPDATE SET enabled = EXCLUDED.enabled,
    token = CASE WHEN $5::bool THEN EXCLUDED.token ELSE github_integrations.token END,
    secret = CASE WHEN $5::bool THEN EXCLUDED.secret ELSE github_integrations.secret END
RETURNING *;

-- name: ItemsByKey :many
-- Work items named by identifier, in a workspace; an identifier is the project's code and the item's number.
SELECT w.id, p.identifier, w.sequence FROM work_items w JOIN projects p ON p.id = w.project_id
WHERE w.workspace_id = $1 AND w.deleted_at IS NULL AND (upper(p.identifier) || '-' || w.sequence) = ANY($2::text[]);

-- name: UpsertPullRequest :exec
INSERT INTO github_pull_requests (id, workspace_id, work_item_id, repository, number, title, url, author, state)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (work_item_id, repository, number) DO UPDATE SET title = EXCLUDED.title, url = EXCLUDED.url, author = EXCLUDED.author, state = EXCLUDED.state, updated_at = now();

-- name: PullRequests :many
SELECT * FROM github_pull_requests WHERE workspace_id = $1 AND work_item_id = $2 ORDER BY updated_at DESC, id LIMIT 50;
