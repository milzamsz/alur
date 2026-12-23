-- step: work_items
-- source: SELECT count(*) FROM legacy.work_items
-- repaired: SELECT count(*) FROM legacy.work_items WHERE start_date > due_date
-- Pending and declined intake requests stay in schema legacy for the intake module. A start date after the
-- due date is dropped. Parents and cycles are set afterwards, once they are known to be in the same project.
INSERT INTO work_items (id, workspace_id, project_id, sequence, title, description, state_id, priority, start_date, due_date, created_by, created_at, updated_at, completed_at, archived_at)
SELECT etl_uuid(wi.id), pr.workspace_id, pr.id, wi.sequence, COALESCE(NULLIF(trim(wi.title), ''), 'Untitled'), COALESCE(wi.description, ''), s.id, wi.priority,
       CASE WHEN wi.start_date > wi.due_date THEN NULL ELSE wi.start_date END, wi.due_date,
       COALESCE((SELECT u.id FROM users u WHERE u.id = etl_uuid(wi.created_by)), pr.created_by),
       wi.created_at, COALESCE(wi.updated_at, wi.created_at), wi.completed_at, wi.archived_at
FROM legacy.work_items wi
JOIN projects pr ON pr.id = etl_uuid(wi.project_id)
JOIN states s ON s.id = etl_uuid(wi.state_id) AND s.project_id = pr.id
WHERE etl_uuid(wi.id) IS NOT NULL AND wi.intake_status IN ('', 'accepted');
-- after
UPDATE work_items w SET parent_id = p.id
FROM legacy.work_items lw
JOIN work_items p ON p.id = etl_uuid(lw.parent_id)
WHERE w.id = etl_uuid(lw.id) AND p.project_id = w.project_id AND p.id <> w.id;
