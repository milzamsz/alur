-- step: comments
-- source: SELECT count(*) FROM legacy.comments
-- Comments by a bot or an outside requester have no person in v2 and stay in schema legacy.
INSERT INTO comments (id, workspace_id, work_item_id, author_id, body, created_at, edited_at)
SELECT etl_uuid(c.id), w.workspace_id, w.id, u.id, c.body, c.created_at,
       CASE WHEN c.updated_at > c.created_at THEN c.updated_at END
FROM legacy.comments c
JOIN work_items w ON w.id = etl_uuid(c.work_item_id)
JOIN users u ON u.id = etl_uuid(c.author_id)
WHERE etl_uuid(c.id) IS NOT NULL AND length(trim(c.body)) > 0;
