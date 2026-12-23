-- step: cycles
-- source: SELECT count(*) FROM legacy.cycles
-- repaired: SELECT count(*) FROM legacy.cycles WHERE (start_date IS NULL) <> (end_date IS NULL) OR start_date > end_date
-- v2 wants both dates or neither, and never an end before the start: a cycle that breaks that becomes a draft.
INSERT INTO cycles (id, workspace_id, project_id, name, description, start_date, end_date, created_by, created_at)
SELECT DISTINCT ON (pr.id, lower(c.name)) etl_uuid(c.id), pr.workspace_id, pr.id, c.name, COALESCE(c.description, ''),
       CASE WHEN c.start_date IS NOT NULL AND c.end_date IS NOT NULL AND c.start_date <= c.end_date THEN c.start_date END,
       CASE WHEN c.start_date IS NOT NULL AND c.end_date IS NOT NULL AND c.start_date <= c.end_date THEN c.end_date END,
       COALESCE((SELECT u.id FROM users u WHERE u.id = etl_uuid(c.created_by)), pr.created_by), c.created_at
FROM legacy.cycles c JOIN projects pr ON pr.id = etl_uuid(c.project_id)
WHERE etl_uuid(c.id) IS NOT NULL AND length(trim(c.name)) > 0
ORDER BY pr.id, lower(c.name), c.created_at, c.id;
-- after
UPDATE work_items w SET cycle_id = c.id
FROM legacy.work_items lw JOIN cycles c ON c.id = etl_uuid(lw.cycle_id)
WHERE w.id = etl_uuid(lw.id) AND c.project_id = w.project_id;
