-- step: projects
-- source: SELECT count(*) FROM legacy.projects
-- repaired: SELECT count(*) FROM legacy.projects WHERE identifier <> upper(identifier)
-- Codes are upper-cased. A feature is switched on when the project has data for it, so nothing disappears
-- from the sidebar. item_sequence is the last number v1 handed out (next_sequence is the next one).
INSERT INTO projects (id, workspace_id, identifier, name, description, icon, visibility, lead_id, features, archived_at, created_by, created_at, updated_at, item_sequence)
SELECT DISTINCT ON (etl_uuid(p.workspace_id), upper(p.identifier))
    etl_uuid(p.id), etl_uuid(p.workspace_id), upper(p.identifier), p.name, COALESCE(p.description, ''), COALESCE(p.icon, ''), p.visibility,
    (SELECT u.id FROM users u WHERE u.id = etl_uuid(p.lead_id)),
    jsonb_build_object(
        'views', true, 'pages', true,
        'cycles',  EXISTS (SELECT 1 FROM legacy.cycles c WHERE c.project_id = p.id),
        'modules', EXISTS (SELECT 1 FROM legacy.modules m WHERE m.project_id = p.id),
        'intake',  COALESCE(p.intake_token, '') <> ''),
    p.archived_at,
    COALESCE((SELECT u.id FROM users u WHERE u.id = etl_uuid(p.created_by)), w.created_by),
    p.created_at, COALESCE(p.updated_at, p.created_at),
    GREATEST(p.next_sequence - 1, COALESCE((SELECT max(wi.sequence) FROM legacy.work_items wi WHERE wi.project_id = p.id), 0))
FROM legacy.projects p
JOIN workspaces w ON w.id = etl_uuid(p.workspace_id)
WHERE etl_uuid(p.id) IS NOT NULL AND upper(p.identifier) ~ '^[A-Z0-9]{1,10}$' AND length(p.name) > 0
ORDER BY etl_uuid(p.workspace_id), upper(p.identifier), p.created_at, p.id;
