-- name: Insert :exec
INSERT INTO notifications (id, workspace_id, user_id, event_id, kind, actor_id, project_id, work_item_id, identifier, title)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (event_id, user_id, kind) DO NOTHING;

-- name: ItemForNotify :one
SELECT w.id, w.project_id, w.created_by, w.sequence, w.title, p.identifier AS project_identifier
FROM work_items w JOIN projects p ON p.id = w.project_id
WHERE w.workspace_id = $1 AND w.id = $2;

-- name: ItemAssignees :many
SELECT user_id FROM work_item_assignees WHERE workspace_id = $1 AND work_item_id = $2;

-- name: CanSee :one
-- True when the person could see the project: owner or admin, a project role, or a member on a public project.
SELECT EXISTS (
    SELECT 1 FROM workspace_members m
    JOIN projects p ON p.workspace_id = m.workspace_id AND p.id = @project_id
    LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = m.user_id
    WHERE m.workspace_id = @workspace_id AND m.user_id = @user_id
      AND (m.role IN ('owner', 'admin') OR pm.user_id IS NOT NULL OR (m.role = 'member' AND p.visibility = 'public'))
)::boolean AS ok;

-- name: List :many
SELECT n.id, n.kind, n.actor_id, u.email AS actor_email, n.identifier, n.title, n.created_at, n.read_at
FROM notifications n LEFT JOIN users u ON u.id = n.actor_id
WHERE n.workspace_id = @workspace_id AND n.user_id = @user_id
  AND (NOT @unread_only::boolean OR n.read_at IS NULL)
  -- a cursor: only what is older than the last notification the caller has seen
  AND (sqlc.narg('after_at')::timestamptz IS NULL OR (n.created_at, n.id) < (sqlc.narg('after_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY n.created_at DESC, n.id DESC
LIMIT @page_limit;

-- name: UnreadCount :one
SELECT count(*)::int FROM notifications WHERE workspace_id = $1 AND user_id = $2 AND read_at IS NULL;

-- name: MarkRead :execrows
UPDATE notifications SET read_at = now() WHERE workspace_id = $1 AND user_id = $2 AND id = $3 AND read_at IS NULL;

-- name: MarkAllRead :exec
UPDATE notifications SET read_at = now() WHERE workspace_id = $1 AND user_id = $2 AND read_at IS NULL;

-- name: CommentBody :one
SELECT body FROM comments WHERE workspace_id = $1 AND id = $2;

-- name: MembersByEmail :many
-- The people of the workspace behind these (lower-case) addresses. Whoever else is named is nobody here.
SELECT m.user_id FROM workspace_members m JOIN users u ON u.id = m.user_id
WHERE m.workspace_id = $1 AND lower(u.email::text) = ANY(@emails::text[]);

-- name: ItemSubscribers :many
SELECT user_id FROM work_item_subscribers WHERE workspace_id = $1 AND work_item_id = $2;
