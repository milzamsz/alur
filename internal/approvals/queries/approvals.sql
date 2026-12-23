-- name: Consume :one
-- Uses an approval, once. The row is changed in the same statement that finds it, so two concurrent calls
-- cannot both use it.
UPDATE mcp_approvals SET status = 'used', used_at = now()
WHERE workspace_id = @workspace_id AND user_id = @user_id AND tool = @tool AND args_hash = @args_hash
  AND status = 'approved' AND expires_at > now()
RETURNING id;

-- name: RecentlyDenied :one
SELECT EXISTS (
    SELECT 1 FROM mcp_approvals
    WHERE workspace_id = @workspace_id AND user_id = @user_id AND tool = @tool AND args_hash = @args_hash
      AND status = 'denied' AND decided_at > now() - interval '10 minutes'
) AS denied;

-- name: Request :one
-- Asks for approval, or finds the live request for the same call. A request that has run out of time
-- starts over as pending, so an old approval cannot be revived by asking again.
INSERT INTO mcp_approvals (id, workspace_id, user_id, token_id, tool, args_hash, summary, args, expires_at)
VALUES (@id, @workspace_id, @user_id, @token_id, @tool, @args_hash, @summary, @args, now() + interval '10 minutes')
ON CONFLICT (workspace_id, user_id, tool, args_hash) WHERE status IN ('pending', 'approved')
DO UPDATE SET
    status     = CASE WHEN mcp_approvals.expires_at <= now() THEN 'pending' ELSE mcp_approvals.status END,
    expires_at = CASE WHEN mcp_approvals.expires_at <= now() THEN EXCLUDED.expires_at ELSE mcp_approvals.expires_at END,
    created_at = CASE WHEN mcp_approvals.expires_at <= now() THEN now() ELSE mcp_approvals.created_at END,
    summary    = EXCLUDED.summary
RETURNING id, status;

-- name: ListPending :many
SELECT a.id, w.slug AS workspace_slug, w.name AS workspace_name, a.tool, a.summary, a.args, a.created_at, a.expires_at,
       coalesce(t.name, '') AS token_name
FROM mcp_approvals a
JOIN workspaces w ON w.id = a.workspace_id
LEFT JOIN api_tokens t ON t.id = a.token_id
WHERE a.user_id = @user_id AND a.status = 'pending' AND a.expires_at > now()
ORDER BY a.created_at DESC;

-- name: Decide :one
-- Only the person the request is for, only while it waits and has not expired.
UPDATE mcp_approvals SET status = @status::text, decided_at = now()
WHERE id = @id AND user_id = @user_id AND status = 'pending' AND expires_at > now()
RETURNING workspace_id, tool;

-- name: DeleteOld :exec
DELETE FROM mcp_approvals WHERE user_id = @user_id AND created_at < now() - interval '7 days';
