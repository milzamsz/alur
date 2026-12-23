-- step: project_members
-- source: SELECT count(*) FROM legacy.project_members
INSERT INTO project_members (workspace_id, project_id, user_id, role, created_at)
SELECT DISTINCT ON (pr.id, u.id) pr.workspace_id, pr.id, u.id, pm.role, pm.created_at
FROM legacy.project_members pm
JOIN projects pr ON pr.id = etl_uuid(pm.project_id)
JOIN users u ON u.id = etl_uuid(pm.user_id)
ORDER BY pr.id, u.id, pm.created_at;
