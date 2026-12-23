-- How far workspaces get, counted over the whole installation. No row says which workspace or which person: only
-- how many reached each step, and how long activation took.
-- name: Adoption :one
SELECT
  (SELECT COUNT(*) FROM workspaces)::int AS workspaces,
  (SELECT COUNT(*) FROM workspaces WHERE created_at > now() - interval '30 days')::int AS new_last_30_days,
  (SELECT COUNT(DISTINCT workspace_id) FROM projects WHERE archived_at IS NULL)::int AS with_project,
  (SELECT COUNT(*) FROM (SELECT 1 FROM work_items GROUP BY workspace_id HAVING COUNT(*) >= 5) x)::int AS with_five_work_items,
  (SELECT COUNT(DISTINCT workspace_id) FROM pages WHERE archived_at IS NULL)::int AS with_page,
  (SELECT COUNT(*) FROM (
      SELECT workspace_id FROM workspace_members WHERE role <> 'guest' GROUP BY workspace_id HAVING COUNT(*) >= 2
      UNION
      SELECT workspace_id FROM workspace_invitations WHERE role <> 'guest' AND revoked_at IS NULL GROUP BY workspace_id
  ) y)::int AS with_colleague,
  (SELECT COUNT(*) FROM workspace_activations)::int AS activated,
  COALESCE((SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM a.activated_at - w.created_at) / 3600)
            FROM workspace_activations a JOIN workspaces w ON w.id = a.workspace_id), 0)::float8 AS median_hours_to_activation,
  COALESCE((SELECT percentile_cont(0.9) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM a.activated_at - w.created_at) / 3600)
            FROM workspace_activations a JOIN workspaces w ON w.id = a.workspace_id), 0)::float8 AS p90_hours_to_activation;

-- Workspaces by the month they were created, and how many of them activated. A month with fewer than min_size workspaces is
-- left out: a small group would point at the people in it.
-- name: AdoptionCohorts :many
SELECT to_char(date_trunc('month', w.created_at), 'YYYY-MM') AS month,
       COUNT(*)::int AS workspaces,
       COUNT(a.workspace_id)::int AS activated
FROM workspaces w LEFT JOIN workspace_activations a ON a.workspace_id = w.id
GROUP BY 1
HAVING COUNT(*) >= sqlc.arg(min_size)::int
ORDER BY 1 DESC;
