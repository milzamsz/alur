-- step: module_work_items
-- source: SELECT count(*) FROM (SELECT DISTINCT work_item_id, module_id FROM legacy.work_item_modules) x
-- v1 also tied an item to a milestone; milestones are not in v2 yet and stay in schema legacy.
INSERT INTO module_work_items (workspace_id, project_id, module_id, work_item_id)
SELECT DISTINCT w.workspace_id, w.project_id, m.id, w.id
FROM legacy.work_item_modules l
JOIN work_items w ON w.id = etl_uuid(l.work_item_id)
JOIN modules m ON m.id = etl_uuid(l.module_id) AND m.project_id = w.project_id;
