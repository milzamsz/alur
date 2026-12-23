-- step: pages
-- source: SELECT count(*) FROM legacy.pages
-- A page with no project belongs to the workspace wiki. The history keeps its order (v1..vn) and the
-- current text becomes the last version, so a restore works as it does for a page made in v2. A page whose
-- text is over 1 MiB is held back.
INSERT INTO pages (id, workspace_id, project_id, scope_id, title, content, version, created_by, created_at, updated_by, updated_at, archived_at)
SELECT etl_uuid(p.id), w.id, pr.id, COALESCE(pr.id, w.id), COALESCE(NULLIF(trim(p.title), ''), 'Untitled'), COALESCE(p.content, ''),
       1 + (SELECT count(*) FROM legacy.page_versions v WHERE v.page_id = p.id)::int,
       COALESCE((SELECT u.id FROM users u WHERE u.id = etl_uuid(p.created_by)), w.created_by), p.created_at,
       COALESCE((SELECT u.id FROM users u WHERE u.id = etl_uuid(p.created_by)), w.created_by), COALESCE(p.updated_at, p.created_at), p.archived_at
FROM legacy.pages p
JOIN workspaces w ON w.id = etl_uuid(p.workspace_id)
LEFT JOIN projects pr ON pr.id = etl_uuid(p.project_id)
WHERE etl_uuid(p.id) IS NOT NULL AND octet_length(COALESCE(p.content, '')) <= 1048576
  AND (COALESCE(p.project_id, '') = '' OR pr.id IS NOT NULL);
-- after
UPDATE pages np SET parent_id = par.id
FROM legacy.pages lp JOIN pages par ON par.id = etl_uuid(lp.parent_id)
WHERE np.id = etl_uuid(lp.id) AND par.scope_id = np.scope_id AND par.id <> np.id;
INSERT INTO page_versions (page_id, version, title, content, created_by, created_at)
SELECT np.id, row_number() OVER (PARTITION BY v.page_id ORDER BY v.created_at, v.id), COALESCE(NULLIF(trim(v.title), ''), 'Untitled'), v.content, np.created_by, v.created_at
FROM legacy.page_versions v JOIN pages np ON np.id = etl_uuid(v.page_id);
INSERT INTO page_versions (page_id, version, title, content, created_by, created_at)
SELECT np.id, np.version, np.title, np.content, np.updated_by, np.updated_at FROM pages np;
