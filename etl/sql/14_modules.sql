-- step: modules
-- source: SELECT count(*) FROM legacy.modules
-- v2 modules have no priority or date precision yet; those v1 fields stay in schema legacy.
INSERT INTO modules (id, workspace_id, project_id, name, description, status, lead_id, start_date, target_date, created_by, created_at)
SELECT DISTINCT ON (pr.id, lower(m.name)) etl_uuid(m.id), pr.workspace_id, pr.id, m.name, COALESCE(m.description, ''), m.status,
       (SELECT u.id FROM users u WHERE u.id = etl_uuid(m.lead_id)), m.start_date,
       CASE WHEN m.start_date > m.target_date THEN NULL ELSE m.target_date END,
       COALESCE((SELECT u.id FROM users u WHERE u.id = etl_uuid(m.created_by)), pr.created_by), m.created_at
FROM legacy.modules m JOIN projects pr ON pr.id = etl_uuid(m.project_id)
WHERE etl_uuid(m.id) IS NOT NULL AND length(trim(m.name)) > 0
ORDER BY pr.id, lower(m.name), m.created_at, m.id;
