-- name: UpdateUserName :exec
UPDATE users SET name = $2 WHERE id = $1;

-- name: ListSessions :many
SELECT id, user_agent, created_at, last_seen_at FROM sessions
WHERE user_id = $1 AND expires_at > now()
ORDER BY last_seen_at DESC;

-- name: DeleteSessionByID :execrows
DELETE FROM sessions WHERE id = $1 AND user_id = $2;
