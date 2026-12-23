-- step: workspace_members
-- source: SELECT count(*) FROM legacy.workspace_members
INSERT INTO workspace_members (workspace_id, user_id, role, created_at)
SELECT DISTINCT ON (etl_uuid(m.workspace_id), etl_uuid(m.user_id)) etl_uuid(m.workspace_id), etl_uuid(m.user_id), m.role, m.created_at
FROM legacy.workspace_members m
WHERE EXISTS (SELECT 1 FROM workspaces w WHERE w.id = etl_uuid(m.workspace_id))
  AND EXISTS (SELECT 1 FROM users u WHERE u.id = etl_uuid(m.user_id))
ORDER BY etl_uuid(m.workspace_id), etl_uuid(m.user_id), m.created_at;
