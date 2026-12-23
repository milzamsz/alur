-- name: CountProjects :one
SELECT COUNT(*)::int FROM projects WHERE workspace_id = $1 AND archived_at IS NULL;

-- name: CountWorkItems :one
SELECT COUNT(*)::int FROM work_items w JOIN projects p ON p.id = w.project_id AND p.workspace_id = w.workspace_id
WHERE w.workspace_id = $1 AND p.archived_at IS NULL;

-- A colleague is another person who belongs to the workspace, or who has been invited to it as a member or admin.
-- A guest is invited into one project, which is sharing, not bringing a colleague.
-- name: CountColleagues :one
SELECT (
    (SELECT COUNT(*) FROM workspace_members m WHERE m.workspace_id = $1 AND m.user_id <> $2 AND m.role <> 'guest')
  + (SELECT COUNT(*) FROM workspace_invitations i WHERE i.workspace_id = $1 AND i.role <> 'guest' AND i.revoked_at IS NULL)
)::int;

-- name: IsDismissed :one
SELECT EXISTS (SELECT 1 FROM onboarding_dismissals WHERE workspace_id = $1 AND user_id = $2);

-- name: Dismiss :exec
INSERT INTO onboarding_dismissals (workspace_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: Activated :one
SELECT activated_at FROM workspace_activations WHERE workspace_id = $1;

-- name: Activate :one
INSERT INTO workspace_activations (workspace_id) VALUES ($1) ON CONFLICT DO NOTHING RETURNING activated_at;
