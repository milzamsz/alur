-- name: InsertPage :one
INSERT INTO pages (id, workspace_id, project_id, scope_id, parent_id, title, content, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8) RETURNING *;

-- name: GetPage :one
SELECT * FROM pages WHERE workspace_id = $1 AND id = $2;

-- name: GetPageForUpdate :one
SELECT * FROM pages WHERE workspace_id = $1 AND id = $2 FOR UPDATE;

-- name: ListPages :many
SELECT p.id, p.parent_id, p.title, p.version, p.updated_at,
  COALESCE((SELECT array_agg(l.label ORDER BY lower(l.label)) FROM page_labels l WHERE l.page_id = p.id), '{}')::text[] AS labels
FROM pages p
WHERE p.workspace_id = $1 AND p.scope_id = $2 AND p.archived_at IS NULL AND page_allows(p.id, $3, false) ORDER BY lower(p.title), p.id;

-- name: PageLabels :many
SELECT label FROM page_labels WHERE page_id = $1 ORDER BY lower(label);

-- name: ClearPageLabels :exec
DELETE FROM page_labels WHERE page_id = $1;

-- name: AddPageLabel :exec
INSERT INTO page_labels (page_id, workspace_id, label) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: UpdatePage :one
UPDATE pages SET
    title     = COALESCE(sqlc.narg('title'), title),
    content   = COALESCE(sqlc.narg('content'), content),
    parent_id = CASE WHEN @set_parent::boolean THEN sqlc.narg('parent_id') ELSE parent_id END,
    version   = version + CASE WHEN @bump::boolean THEN 1 ELSE 0 END,
    updated_by = @actor, updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ArchivePage :exec
UPDATE pages SET archived_at = now(), updated_by = $3, updated_at = now() WHERE workspace_id = $1 AND id = $2;

-- name: InsertPageVersion :exec
INSERT INTO page_versions (page_id, version, title, content, created_by) VALUES ($1, $2, $3, $4, $5);

-- name: ListPageVersions :many
SELECT version, title, created_by, created_at FROM page_versions WHERE page_id = $1 ORDER BY version DESC;

-- name: GetPageVersion :one
SELECT * FROM page_versions WHERE page_id = $1 AND version = $2;

-- name: ParentOf :one
SELECT parent_id FROM pages WHERE workspace_id = $1 AND id = $2;

-- name: LastPageVersionAt :one
SELECT COALESCE(MAX(created_at), 'epoch'::timestamptz)::timestamptz AS at FROM page_versions WHERE page_id = $1;
