-- name: PageExists :one
SELECT EXISTS (SELECT 1 FROM pages WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL);

-- name: AppendUpdate :one
INSERT INTO page_collab_updates (page_id, workspace_id, update) VALUES ($1, $2, $3) RETURNING seq;

-- name: UpdatesAfter :many
SELECT seq, update FROM page_collab_updates WHERE page_id = $1 AND seq > $2 ORDER BY seq;

-- name: CountUpdates :one
SELECT COUNT(*)::int FROM page_collab_updates WHERE page_id = $1;

-- name: GetSnapshot :one
SELECT state, upto_seq FROM page_collab_snapshots WHERE page_id = $1;

-- name: UpsertSnapshot :exec
INSERT INTO page_collab_snapshots (page_id, workspace_id, state, upto_seq) VALUES ($1, $2, $3, $4)
ON CONFLICT (page_id) DO UPDATE SET state = EXCLUDED.state, upto_seq = EXCLUDED.upto_seq, updated_at = now()
WHERE page_collab_snapshots.upto_seq <= EXCLUDED.upto_seq;

-- name: DeleteUpdatesUpTo :exec
DELETE FROM page_collab_updates WHERE page_id = $1 AND seq <= $2;

-- name: ClearPage :exec
DELETE FROM page_collab_updates WHERE page_id = $1;

-- name: ClearSnapshot :exec
DELETE FROM page_collab_snapshots WHERE page_id = $1;

-- name: UserName :one
SELECT name, email FROM users WHERE id = $1;

-- name: WorkspaceSlug :one
SELECT slug::text FROM workspaces WHERE id = $1;

-- name: PageContent :one
SELECT content FROM pages WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL;
