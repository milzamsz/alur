-- name: Get :one
SELECT nav, home FROM user_preferences WHERE workspace_id = $1 AND user_id = $2;

-- name: Put :exec
INSERT INTO user_preferences (workspace_id, user_id, nav, home, updated_at) VALUES ($1, $2, $3, $4, now())
ON CONFLICT (workspace_id, user_id) DO UPDATE SET nav = EXCLUDED.nav, home = EXCLUDED.home, updated_at = now();
