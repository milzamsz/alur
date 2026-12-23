-- step: api_tokens
-- source: SELECT count(*) FROM legacy.api_tokens
-- A token keeps working: v2 stores the same SHA-256 and accepts the pat_ prefix. A token limited to some
-- projects is NOT migrated, because v2 cannot limit one and it would become broader. A token with the admin
-- scope becomes a write token, which is narrower than it was.
INSERT INTO api_tokens (id, user_id, workspace_id, name, token_hash, scope, expires_at, last_used_at, created_at)
SELECT etl_uuid(t.id), u.id, w.id, left(t.name, 80), decode(t.token_hash, 'hex'),
       CASE WHEN t.scopes LIKE '%write%' THEN 'write' ELSE 'read' END, t.expires_at, t.last_used_at, t.created_at
FROM legacy.api_tokens t
JOIN users u ON u.id = etl_uuid(t.user_id)
JOIN workspaces w ON w.id = etl_uuid(t.workspace_id)
JOIN workspace_members m ON m.workspace_id = w.id AND m.user_id = u.id
WHERE etl_uuid(t.id) IS NOT NULL AND COALESCE(t.project_ids, '') IN ('', '[]') AND t.token_hash ~ '^[0-9a-f]{64}$'
  AND (t.expires_at IS NULL OR t.expires_at > now());
