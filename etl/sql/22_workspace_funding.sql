-- step: workspace_funding
-- source: SELECT count(*) FROM legacy.workspace_funding
-- Until when a workspace has paid. A workspace that was held back has no row here either.
INSERT INTO workspace_funding (workspace_id, paid_until)
SELECT w.id, f.paid_until
FROM legacy.workspace_funding f
JOIN workspaces w ON w.id = etl_uuid(f.workspace_id);
