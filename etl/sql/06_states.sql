-- step: states
-- source: SELECT count(*) FROM legacy.states
-- A project keeps exactly one default state: the one v1 marked (the first when several), else the first
-- backlog state, else the first state. Names that differ only in case keep the first by position.
INSERT INTO states (id, workspace_id, project_id, name, state_group, color, sequence, is_default, created_at)
WITH kept AS (
    SELECT DISTINCT ON (pr.id, lower(s.name)) s.id AS old_id, pr.id AS project_id, pr.workspace_id, s.name, s.state_group, s.color, s.position, s.is_default, s.created_at
    FROM legacy.states s JOIN projects pr ON pr.id = etl_uuid(s.project_id)
    WHERE etl_uuid(s.id) IS NOT NULL AND length(trim(s.name)) > 0
    ORDER BY pr.id, lower(s.name), s.position, s.id
), ranked AS (
    SELECT k.*, row_number() OVER (PARTITION BY k.project_id ORDER BY k.position, k.old_id) - 1 AS seq FROM kept k
), pick AS (
    SELECT DISTINCT ON (project_id) project_id, old_id FROM ranked
    ORDER BY project_id, is_default DESC, (state_group = 'backlog') DESC, seq
)
SELECT etl_uuid(r.old_id), r.workspace_id, r.project_id, r.name, r.state_group, COALESCE(r.color, ''), r.seq::int, (r.old_id = pick.old_id), r.created_at
FROM ranked r JOIN pick ON pick.project_id = r.project_id;
-- after
-- A project v1 left without states gets the five standard ones.
INSERT INTO states (id, workspace_id, project_id, name, state_group, color, sequence, is_default)
SELECT gen_random_uuid(), p.workspace_id, p.id, d.name, d.grp, d.color, d.seq, d.def
FROM projects p
CROSS JOIN (VALUES ('Backlog','backlog','#a1a1aa',0,true), ('Todo','unstarted','#71717a',1,false), ('In Progress','started','#f59e0b',2,false),
                   ('Done','completed','#22c55e',3,false), ('Cancelled','cancelled','#ef4444',4,false)) AS d(name, grp, color, seq, def)
WHERE NOT EXISTS (SELECT 1 FROM states s WHERE s.project_id = p.id);
