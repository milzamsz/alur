-- step: work_item_assignees
-- source: SELECT count(*) FROM legacy.work_item_assignees
INSERT INTO work_item_assignees (workspace_id, work_item_id, user_id)
SELECT DISTINCT w.workspace_id, w.id, u.id
FROM legacy.work_item_assignees a
JOIN work_items w ON w.id = etl_uuid(a.work_item_id)
JOIN users u ON u.id = etl_uuid(a.user_id);
