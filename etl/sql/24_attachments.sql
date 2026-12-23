-- step: attachments
-- source: SELECT count(*) FROM legacy.attachments
-- repaired: SELECT count(*) FROM legacy.attachments a WHERE a.name <> btrim(regexp_replace(regexp_replace(a.name, '^.*[/\\]', ''), '[[:cntrl:]]', '', 'g')) OR a.name = '' OR a.content_type !~ '^[^/[:space:]]+/[^/[:space:]]+$'
-- The objects stay where they are in the bucket, so every file keeps its v1 storage key as its object key. A file name
-- loses any path and control characters (and becomes "attachment" if nothing is left), and a content type that is not
-- type/subtype becomes application/octet-stream. Stays in schema legacy: a file whose size is not known (0), one without a
-- person who uploaded it, one on a work item that did not migrate, and a second file under the same storage key (the
-- earliest keeps it).
INSERT INTO attachments (id, workspace_id, work_item_id, object_key, filename, content_type, size_bytes, status, created_by, created_at)
SELECT DISTINCT ON (x.storage_key)
       x.id, x.workspace_id, x.work_item_id, x.storage_key, x.filename, x.content_type, x.size, 'ready', x.uploader, x.created_at
FROM (
  SELECT etl_uuid(a.id) AS id, w.workspace_id, w.id AS work_item_id, a.storage_key,
         COALESCE(NULLIF(left(btrim(regexp_replace(regexp_replace(a.name, '^.*[/\\]', ''), '[[:cntrl:]]', '', 'g')), 255), ''), 'attachment') AS filename,
         CASE WHEN a.content_type ~ '^[^/[:space:]]+/[^/[:space:]]+$' THEN lower(left(a.content_type, 100)) ELSE 'application/octet-stream' END AS content_type,
         a.size, u.id AS uploader, a.created_at
  FROM legacy.attachments a
  JOIN work_items w ON w.id = etl_uuid(a.work_item_id)
  JOIN users u ON u.id = etl_uuid(a.uploaded_by)
  WHERE etl_uuid(a.id) IS NOT NULL AND a.size > 0 AND btrim(a.storage_key) <> ''
) x
ORDER BY x.storage_key, x.created_at, x.id;
