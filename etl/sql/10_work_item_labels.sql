-- step: work_item_labels
-- source: SELECT count(*) FROM legacy.work_item_labels
INSERT INTO work_item_labels (workspace_id, project_id, work_item_id, label_id)
SELECT DISTINCT w.workspace_id, w.project_id, w.id, nl.id
FROM legacy.work_item_labels wl
JOIN legacy.labels ol ON ol.id = wl.label_id
JOIN work_items w ON w.id = etl_uuid(wl.work_item_id)
JOIN labels nl ON nl.project_id = w.project_id AND lower(nl.name) = lower(ol.name);
