-- step: oauth_refresh_tokens
-- source: SELECT count(*) FROM legacy.oauth_tokens WHERE rotated_at IS NULL AND refresh_expires_at > now()
INSERT INTO oauth_refresh_tokens (token_hash, client_id, user_id, workspace_id, scope, expires_at, created_at)
SELECT decode(t.refresh_hash, 'hex'), c.client_id, u.id, w.id, CASE WHEN g.scopes LIKE '%write%' THEN 'write' ELSE 'read' END, t.refresh_expires_at, t.created_at
FROM legacy.oauth_tokens t
JOIN legacy.oauth_grants g ON g.id = t.grant_id
JOIN oauth_clients c ON c.client_id = g.client_id
JOIN users u ON u.id = etl_uuid(g.user_id)
JOIN workspaces w ON w.id = etl_uuid(g.workspace_id)
JOIN workspace_members m ON m.workspace_id = w.id AND m.user_id = u.id
WHERE t.rotated_at IS NULL AND t.refresh_expires_at > now() AND t.refresh_hash ~ '^[0-9a-f]{64}$';
