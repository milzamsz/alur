-- name: AddFavorite :execrows
INSERT INTO favorites (workspace_id, user_id, kind, entity_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- name: RemoveFavorite :execrows
DELETE FROM favorites WHERE workspace_id = $1 AND user_id = $2 AND kind = $3 AND entity_id = $4;

-- name: CountFavorites :one
SELECT count(*)::int FROM favorites WHERE workspace_id = $1 AND user_id = $2;

-- name: ListFavorites :many
-- The person's starred things that they may still open, in the order they placed them, newest star first among equals (same visibility rules as recents).
SELECT kind::text AS kind, id, project::text AS project, label::text AS label, title, sequence::int AS sequence, starred_at, folder_id, position FROM (
  SELECT 'work_item' AS kind, w.id, p.identifier AS project, (p.identifier || '-' || w.sequence)::text AS label, w.title, w.sequence::int AS sequence, f.created_at AS starred_at, f.folder_id, f.position
    FROM favorites f JOIN work_items w ON w.workspace_id = f.workspace_id AND w.id = f.entity_id JOIN projects p ON p.id = w.project_id
   WHERE f.workspace_id = @workspace_id AND f.user_id = @user_id AND f.kind = 'work_item' AND w.archived_at IS NULL AND w.project_id = ANY(@project_ids::uuid[])
  UNION ALL
  SELECT 'page', g.id, COALESCE(p.identifier, '')::text, COALESCE(p.identifier, '')::text, g.title, 0, f.created_at, f.folder_id, f.position
    FROM favorites f JOIN pages g ON g.workspace_id = f.workspace_id AND g.id = f.entity_id LEFT JOIN projects p ON p.id = g.project_id
   WHERE f.workspace_id = @workspace_id AND f.user_id = @user_id AND f.kind = 'page' AND g.archived_at IS NULL AND page_allows(g.id, @user_id, false)
     AND ((g.project_id IS NULL AND @wiki::boolean) OR g.project_id = ANY(@project_ids::uuid[]))
  UNION ALL
  SELECT 'project', p.id, p.identifier::text, p.identifier::text, p.name, 0, f.created_at, f.folder_id, f.position
    FROM favorites f JOIN projects p ON p.workspace_id = f.workspace_id AND p.id = f.entity_id
   WHERE f.workspace_id = @workspace_id AND f.user_id = @user_id AND f.kind = 'project' AND p.archived_at IS NULL AND p.id = ANY(@project_ids::uuid[])
) x
ORDER BY position, starred_at DESC, id
LIMIT 100;

-- name: ListFavoriteFolders :many
SELECT id, name, position FROM favorite_folders WHERE workspace_id = $1 AND user_id = $2 ORDER BY position, created_at, id;

-- name: CountFavoriteFolders :one
SELECT count(*)::int FROM favorite_folders WHERE workspace_id = $1 AND user_id = $2;

-- name: CreateFavoriteFolder :one
-- A new folder goes first.
INSERT INTO favorite_folders (workspace_id, user_id, name, position)
VALUES ($1, $2, $3, COALESCE((SELECT min(position) - 1 FROM favorite_folders WHERE workspace_id = $1 AND user_id = $2), 0))
RETURNING id, name, position;

-- name: RenameFavoriteFolder :one
UPDATE favorite_folders SET name = $4 WHERE workspace_id = $1 AND user_id = $2 AND id = $3 RETURNING id, name, position;

-- name: DeleteFavoriteFolder :execrows
DELETE FROM favorite_folders WHERE workspace_id = $1 AND user_id = $2 AND id = $3;

-- name: SetFolderPosition :execrows
UPDATE favorite_folders SET position = $4 WHERE workspace_id = $1 AND user_id = $2 AND id = $3;

-- name: PlaceFavorite :execrows
UPDATE favorites SET folder_id = $5, position = $6 WHERE workspace_id = $1 AND user_id = $2 AND kind = $3 AND entity_id = $4;

-- name: ListProjectOrder :many
SELECT project_id FROM project_order WHERE workspace_id = $1 AND user_id = $2 ORDER BY position;

-- name: ClearProjectOrder :exec
DELETE FROM project_order WHERE workspace_id = $1 AND user_id = $2;

-- name: SetProjectPosition :exec
INSERT INTO project_order (workspace_id, user_id, project_id, position)
SELECT $1, $2, p.id, $4 FROM projects p WHERE p.workspace_id = $1 AND p.id = $3;
