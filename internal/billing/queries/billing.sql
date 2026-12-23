-- name: GetPeriod :one
SELECT * FROM funding_periods WHERE month = $1;

-- name: LastPeriodBefore :one
SELECT * FROM funding_periods WHERE month < $1 ORDER BY month DESC LIMIT 1;

-- name: InsertPeriod :exec
INSERT INTO funding_periods (month, cost_infra_cents, cost_people_cents, cost_support_cents, carry_in_cents, missed_streak)
VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (month) DO NOTHING;

-- name: SetCosts :exec
UPDATE funding_periods SET cost_infra_cents = $2, cost_people_cents = $3, cost_support_cents = $4, updated_by = $5, updated_at = now() WHERE month = $1;

-- name: Collected :one
SELECT COALESCE(SUM(amount_cents), 0)::bigint AS total, COUNT(DISTINCT workspace_id)::int AS contributors
FROM contributions WHERE status = 'paid' AND paid_at >= $1 AND paid_at < $2;

-- name: InsertContribution :one
INSERT INTO contributions (id, workspace_id, amount_cents, months, provider, provider_ref, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: SetProviderRef :exec
UPDATE contributions SET provider_ref = $2 WHERE id = $1;

-- name: GetContribution :one
SELECT * FROM contributions WHERE id = $1;

-- name: LockContribution :one
SELECT * FROM contributions WHERE id = $1 FOR UPDATE;

-- name: MarkPaid :exec
UPDATE contributions SET status = 'paid', paid_at = $2, settled_by = $3 WHERE id = $1;

-- name: MarkFailed :exec
UPDATE contributions SET status = 'failed', settled_by = $2 WHERE id = $1;

-- name: MarkRefunded :exec
UPDATE contributions SET status = 'refunded', refunded_at = $2, settled_by = $3 WHERE id = $1;

-- name: ListContributions :many
SELECT * FROM contributions WHERE workspace_id = $1 AND status <> 'failed' ORDER BY created_at DESC LIMIT 24;

-- name: ListPending :many
SELECT c.*, w.name AS workspace_name, w.slug::text AS workspace_slug
FROM contributions c JOIN workspaces w ON w.id = c.workspace_id
WHERE c.status = 'pending' ORDER BY c.created_at;

-- name: GetPaidUntil :one
SELECT paid_until FROM workspace_funding WHERE workspace_id = $1;

-- name: ExtendPaidUntil :exec
INSERT INTO workspace_funding (workspace_id, paid_until) VALUES (sqlc.arg(workspace_id), (sqlc.arg(today)::date + make_interval(0, sqlc.arg(months)::int))::date)
ON CONFLICT (workspace_id) DO UPDATE SET paid_until = (GREATEST(workspace_funding.paid_until, sqlc.arg(today)::date) + make_interval(0, sqlc.arg(months)::int))::date;

-- name: ShortenPaidUntil :exec
UPDATE workspace_funding SET paid_until = (paid_until - make_interval(0, sqlc.arg(months)::int))::date WHERE workspace_id = sqlc.arg(workspace_id);

-- name: InsertPaymentEvent :one
INSERT INTO payment_events (provider, event_key, contribution_id, state, amount_cents, outcome)
VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (provider, event_key) DO NOTHING RETURNING id;

-- name: WorkspaceCreatedAt :one
SELECT created_at, name FROM workspaces WHERE id = $1;

-- name: CountMembers :one
SELECT COUNT(*)::bigint FROM workspace_members WHERE workspace_id = $1 AND role <> 'guest';

-- name: CountAllMembers :one
SELECT COUNT(*)::bigint FROM workspace_members WHERE role <> 'guest';
