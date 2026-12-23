-- name: AddItemReaction :exec
INSERT INTO work_item_reactions (workspace_id, work_item_id, user_id, emoji) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- name: RemoveItemReaction :exec
DELETE FROM work_item_reactions WHERE workspace_id = $1 AND work_item_id = $2 AND user_id = $3 AND emoji = $4;

-- name: ItemReactions :many
SELECT emoji, count(*)::int AS n, bool_or(user_id = @user_id)::boolean AS mine
FROM work_item_reactions WHERE workspace_id = @workspace_id AND work_item_id = @work_item_id
GROUP BY emoji ORDER BY min(created_at), emoji;

-- name: AddCommentReaction :exec
INSERT INTO comment_reactions (workspace_id, comment_id, user_id, emoji) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- name: RemoveCommentReaction :exec
DELETE FROM comment_reactions WHERE workspace_id = $1 AND comment_id = $2 AND user_id = $3 AND emoji = $4;

-- name: CommentReactions :many
SELECT comment_id, emoji, count(*)::int AS n, bool_or(user_id = @user_id)::boolean AS mine
FROM comment_reactions WHERE workspace_id = @workspace_id AND comment_id = ANY(@comment_ids::uuid[])
GROUP BY comment_id, emoji ORDER BY min(created_at), emoji;
