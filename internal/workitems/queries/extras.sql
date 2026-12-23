-- name: InsertLabel :one
INSERT INTO labels (id, workspace_id, project_id, name, color) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: ListLabels :many
SELECT * FROM labels WHERE workspace_id = $1 AND project_id = $2 ORDER BY lower(name);

-- name: GetLabel :one
SELECT * FROM labels WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: UpdateLabel :one
UPDATE labels SET name = COALESCE(sqlc.narg('name'), name), color = COALESCE(sqlc.narg('color'), color)
WHERE workspace_id = @workspace_id AND project_id = @project_id AND id = @id RETURNING *;

-- name: DeleteLabel :exec
DELETE FROM labels WHERE workspace_id = $1 AND project_id = $2 AND id = $3;

-- name: ClearItemLabels :exec
DELETE FROM work_item_labels WHERE work_item_id = $1;

-- name: AddItemLabel :exec
INSERT INTO work_item_labels (workspace_id, project_id, work_item_id, label_id) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: RemoveItemLabel :exec
DELETE FROM work_item_labels WHERE workspace_id = $1 AND project_id = $2 AND work_item_id = $3 AND label_id = $4;

-- name: ListItemLabels :many
SELECT work_item_id, label_id FROM work_item_labels WHERE workspace_id = $1 AND work_item_id = ANY($2::uuid[]);

-- name: InsertComment :one
INSERT INTO comments (id, workspace_id, work_item_id, author_id, body) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: ListComments :many
SELECT * FROM comments WHERE workspace_id = $1 AND work_item_id = $2 ORDER BY created_at, id;

-- name: GetComment :one
SELECT * FROM comments WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3;

-- name: EditComment :one
UPDATE comments SET body = $4, edited_at = now() WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3 RETURNING *;

-- name: DeleteComment :exec
DELETE FROM comments WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3;

-- name: InsertRelation :exec
INSERT INTO work_item_relations (workspace_id, work_item_id, related_id, relation, created_by) VALUES ($1, $2, $3, $4, $5);

-- name: DeleteRelation :execrows
DELETE FROM work_item_relations
WHERE workspace_id = $1 AND ((work_item_id = $2 AND related_id = $3) OR (work_item_id = $3 AND related_id = $2));

-- name: ListRelations :many
SELECT r.work_item_id, r.related_id, r.relation, w.sequence AS related_sequence, w.title AS related_title, p.identifier AS related_project, p.id AS related_project_id
FROM work_item_relations r
JOIN work_items w ON w.workspace_id = r.workspace_id AND w.id = CASE WHEN r.work_item_id = @item THEN r.related_id ELSE r.work_item_id END
JOIN projects p ON p.id = w.project_id
WHERE r.workspace_id = @workspace_id AND (r.work_item_id = @item OR r.related_id = @item);

-- name: Subscribe :exec
INSERT INTO work_item_subscribers (workspace_id, work_item_id, user_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: Unsubscribe :exec
DELETE FROM work_item_subscribers WHERE workspace_id = $1 AND work_item_id = $2 AND user_id = $3;

-- name: SubscriptionOf :one
SELECT EXISTS (SELECT 1 FROM work_item_subscribers s WHERE s.workspace_id = $1 AND s.work_item_id = $2 AND s.user_id = $3)::boolean AS subscribed,
       (SELECT count(*) FROM work_item_subscribers f WHERE f.workspace_id = $1 AND f.work_item_id = $2)::int AS followers;

-- name: ListLinks :many
-- The web links of an item, without the old page addresses of pages that are now linked for real (those rows stay in the
-- table, so a rollback loses nothing, but the page shows once, under Pages).
SELECT l.id, l.title, l.url, l.created_by, l.created_at FROM work_item_links l
WHERE l.workspace_id = $1 AND l.work_item_id = $2
  AND NOT EXISTS (
    SELECT 1 FROM work_item_pages wp
    WHERE wp.work_item_id = l.work_item_id
      AND l.url ~ '/(projects/[^/?#]+/pages|wiki)\?page=[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}'
      AND wp.page_id::text = lower(substring(l.url from '/(?:projects/[^/?#]+/pages|wiki)\?page=([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})'))
  )
ORDER BY l.created_at, l.id;

-- name: CountLinks :one
SELECT count(*)::int FROM work_item_links WHERE workspace_id = $1 AND work_item_id = $2;

-- name: InsertLink :one
INSERT INTO work_item_links (id, workspace_id, work_item_id, title, url, created_by) VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, title, url, created_by, created_at;

-- name: DeleteLink :execrows
DELETE FROM work_item_links WHERE workspace_id = $1 AND work_item_id = $2 AND id = $3;

-- name: InsertActivity :exec
INSERT INTO work_item_activity (id, workspace_id, work_item_id, actor_id, field, old_value, new_value) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListActivity :many
SELECT a.id, a.actor_id, COALESCE(NULLIF(u.name, ''), u.email::text, '')::text AS actor, a.field, a.old_value, a.new_value, a.created_at
FROM work_item_activity a LEFT JOIN users u ON u.id = a.actor_id
WHERE a.workspace_id = $1 AND a.work_item_id = $2
ORDER BY a.created_at DESC, a.id DESC
LIMIT 100;

-- name: StateName :one
SELECT name FROM states WHERE workspace_id = $1 AND id = $2;

-- name: UserLabel :one
SELECT COALESCE(NULLIF(name, ''), email::text)::text AS label FROM users WHERE id = $1;

-- name: ItemKey :one
SELECT (p.identifier || '-' || w.sequence)::text AS key FROM work_items w JOIN projects p ON p.id = w.project_id WHERE w.workspace_id = $1 AND w.id = $2;

-- name: CountItemPages :many
-- How many pages are linked to each of the items, counting only the pages the caller may see (the same rule as
-- ListItemPages: a project page needs its project in the ids the caller passes, a wiki page is closed to guests, and the
-- page's own sharing applies).
SELECT wp.work_item_id, count(*)::int AS pages
FROM work_item_pages wp
JOIN pages p ON p.id = wp.page_id
WHERE wp.workspace_id = @workspace_id AND wp.work_item_id = ANY(@item_ids::uuid[]) AND p.workspace_id = @workspace_id
  AND (CASE WHEN p.project_id IS NULL THEN NOT @guest::boolean ELSE p.project_id = ANY(@project_ids::uuid[]) END)
  AND page_allows(p.id, @user_id, false)
GROUP BY wp.work_item_id;

-- name: ListItemPages :many
-- The pages linked to one item that the caller may see: a project page needs the project in the ids the caller passes
-- (the projects module decides who sees which project), a wiki page is closed to guests, and a page's own sharing
-- applies on top. An archived page is still listed.
SELECT p.id AS page_id, p.title, pr.identifier AS project, (p.archived_at IS NOT NULL)::boolean AS archived,
       wp.created_at AS linked_at, wp.created_by AS linked_by
FROM work_item_pages wp
JOIN pages p ON p.id = wp.page_id
LEFT JOIN projects pr ON pr.workspace_id = p.workspace_id AND pr.id = p.project_id
WHERE wp.workspace_id = @workspace_id AND wp.work_item_id = @work_item_id
  AND p.workspace_id = @workspace_id
  AND (CASE WHEN p.project_id IS NULL THEN NOT @guest::boolean ELSE p.project_id = ANY(@project_ids::uuid[]) END)
  AND page_allows(p.id, @user_id, false)
ORDER BY wp.created_at, p.id;

-- name: PageScope :one
-- Where a page lives (project_id is null for the wiki) and whether it is archived.
SELECT project_id, (archived_at IS NOT NULL)::boolean AS archived FROM pages WHERE workspace_id = $1 AND id = $2;

-- name: InsertItemPage :execrows
INSERT INTO work_item_pages (workspace_id, work_item_id, page_id, created_by) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- name: DeleteItemPage :execrows
DELETE FROM work_item_pages WHERE workspace_id = $1 AND work_item_id = $2 AND page_id = $3;

-- name: ListPageBacklinks :many
-- The work items a page is linked to, in the projects the caller passes (the ones they may see), newest change first.
SELECT w.id, (pr.identifier || '-' || w.sequence)::text AS identifier, w.title, s.name AS state, s.state_group, pr.identifier AS project
FROM work_item_pages wp
JOIN work_items w ON w.workspace_id = wp.workspace_id AND w.id = wp.work_item_id
JOIN states s ON s.id = w.state_id
JOIN projects pr ON pr.id = w.project_id
WHERE wp.workspace_id = @workspace_id AND wp.page_id = @page_id AND w.archived_at IS NULL
  AND w.project_id = ANY(@project_ids::uuid[])
ORDER BY w.updated_at DESC, w.id
LIMIT 200;
