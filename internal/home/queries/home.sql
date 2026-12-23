-- name: ListLinks :many
SELECT id, title, url, created_at FROM quick_links WHERE workspace_id = $1 AND owner_id = $2 ORDER BY created_at DESC, id DESC;

-- name: CountLinks :one
SELECT count(*)::int FROM quick_links WHERE workspace_id = $1 AND owner_id = $2;

-- name: InsertLink :one
INSERT INTO quick_links (id, workspace_id, owner_id, title, url) VALUES ($1, $2, $3, $4, $5)
RETURNING id, title, url, created_at;

-- name: UpdateLink :one
UPDATE quick_links SET title = COALESCE(sqlc.narg('title'), title), url = COALESCE(sqlc.narg('url'), url)
WHERE workspace_id = @workspace_id AND owner_id = @owner_id AND id = @id
RETURNING id, title, url, created_at;

-- name: DeleteLink :execrows
DELETE FROM quick_links WHERE workspace_id = $1 AND owner_id = $2 AND id = $3;

-- name: EntityExists :one
-- True when the thing is in this workspace ($1 workspace, $2 kind, $3 id). Whether the person may open it is decided
-- when the list is read.
SELECT CASE $2::text
  WHEN 'work_item' THEN EXISTS (SELECT 1 FROM work_items w WHERE w.workspace_id = $1 AND w.id = $3)
  WHEN 'page'      THEN EXISTS (SELECT 1 FROM pages g WHERE g.workspace_id = $1 AND g.id = $3)
  WHEN 'project'   THEN EXISTS (SELECT 1 FROM projects p WHERE p.workspace_id = $1 AND p.id = $3)
  ELSE false END::boolean AS found;

-- name: RecordVisit :exec
INSERT INTO recent_visits (workspace_id, user_id, kind, entity_id) VALUES ($1, $2, $3, $4)
ON CONFLICT (workspace_id, user_id, kind, entity_id) DO UPDATE SET visited_at = now();

-- name: PruneVisits :exec
-- Keeps the newest 50 of a person's visits in a workspace.
DELETE FROM recent_visits r
WHERE r.workspace_id = $1 AND r.user_id = $2
  AND (r.kind, r.entity_id) NOT IN (
    SELECT kind, entity_id FROM recent_visits WHERE workspace_id = $1 AND user_id = $2 ORDER BY visited_at DESC LIMIT 50);

-- name: ListRecents :many
-- The newest things the person opened that they may still open: work items and projects of the projects they can
-- see (the caller passes their ids), and pages of those projects or of the workspace wiki (not for guests).
SELECT kind::text AS kind, id, project::text AS project, label::text AS label, title, sequence::int AS sequence, visited_at FROM (
  SELECT 'work_item' AS kind, w.id, p.identifier AS project, (p.identifier || '-' || w.sequence)::text AS label, w.title, w.sequence::int AS sequence, v.visited_at
    FROM recent_visits v JOIN work_items w ON w.workspace_id = v.workspace_id AND w.id = v.entity_id JOIN projects p ON p.id = w.project_id
   WHERE v.workspace_id = @workspace_id AND v.user_id = @user_id AND v.kind = 'work_item' AND w.archived_at IS NULL AND w.project_id = ANY(@project_ids::uuid[])
  UNION ALL
  SELECT 'page', g.id, COALESCE(p.identifier, '')::text, COALESCE(p.identifier, '')::text, g.title, 0, v.visited_at
    FROM recent_visits v JOIN pages g ON g.workspace_id = v.workspace_id AND g.id = v.entity_id LEFT JOIN projects p ON p.id = g.project_id
   WHERE v.workspace_id = @workspace_id AND v.user_id = @user_id AND v.kind = 'page' AND g.archived_at IS NULL AND page_allows(g.id, @user_id, false)
     AND ((g.project_id IS NULL AND @wiki::boolean) OR g.project_id = ANY(@project_ids::uuid[]))
  UNION ALL
  SELECT 'project', p.id, p.identifier::text, p.identifier::text, p.name, 0, v.visited_at
    FROM recent_visits v JOIN projects p ON p.workspace_id = v.workspace_id AND p.id = v.entity_id
   WHERE v.workspace_id = @workspace_id AND v.user_id = @user_id AND v.kind = 'project' AND p.archived_at IS NULL AND p.id = ANY(@project_ids::uuid[])
) x
WHERE (sqlc.narg('kind')::text IS NULL OR kind = sqlc.narg('kind'))
ORDER BY visited_at DESC
LIMIT 20;
