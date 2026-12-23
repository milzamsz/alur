-- step: labels
-- source: SELECT count(*) FROM legacy.labels
-- v2 has no label groups yet: a group becomes a plain label. Names that differ only in case keep the first.
INSERT INTO labels (id, workspace_id, project_id, name, color, created_at)
SELECT DISTINCT ON (pr.id, lower(l.name)) etl_uuid(l.id), pr.workspace_id, pr.id, l.name, COALESCE(l.color, ''), l.created_at
FROM legacy.labels l JOIN projects pr ON pr.id = etl_uuid(l.project_id)
WHERE etl_uuid(l.id) IS NOT NULL AND length(trim(l.name)) > 0
ORDER BY pr.id, lower(l.name), l.created_at, l.id;
