-- step: workspaces
-- source: SELECT count(*) FROM legacy.workspaces
-- A workspace whose address does not fit the v2 rule, or whose creator was not migrated, is held back.
INSERT INTO workspaces (id, slug, name, created_by, created_at, updated_at)
SELECT etl_uuid(w.id), w.slug, w.name, etl_uuid(w.created_by), w.created_at, COALESCE(w.updated_at, w.created_at)
FROM legacy.workspaces w
WHERE etl_uuid(w.id) IS NOT NULL
  AND w.slug ~ '^[a-z0-9][a-z0-9-]{1,38}$'
  AND EXISTS (SELECT 1 FROM users u WHERE u.id = etl_uuid(w.created_by));
