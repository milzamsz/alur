-- step: work_item_relations
-- source: SELECT count(*) FROM legacy.work_item_relations
-- v2 keeps one relation per pair of items: when v1 holds both directions, the oldest wins.
INSERT INTO work_item_relations (workspace_id, work_item_id, related_id, relation, created_by, created_at)
SELECT DISTINCT ON (least(a.id, b.id), greatest(a.id, b.id)) a.workspace_id, a.id, b.id, r.relation, a.created_by, r.created_at
FROM legacy.work_item_relations r
JOIN work_items a ON a.id = etl_uuid(r.work_item_id)
JOIN work_items b ON b.id = etl_uuid(r.related_id)
WHERE a.id <> b.id AND a.workspace_id = b.workspace_id
ORDER BY least(a.id, b.id), greatest(a.id, b.id), r.created_at, r.id;
