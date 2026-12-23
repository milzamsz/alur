-- step: contributions
-- source: SELECT count(*) FROM legacy.contributions
-- repaired: SELECT count(*) FROM legacy.contributions WHERE lower(provider) NOT IN ('payssion', 'manual') OR (status = 'paid') <> (paid_at IS NOT NULL)
-- Money is not dropped for being untidy. A contribution with no provider was settled by hand, so it becomes manual. A paid
-- one without a date is dated by when it was made; a pending or failed one carries no paid date. The id is kept when it is
-- a UUID, so a notification from the payment provider for an old order still finds its contribution. One whose workspace
-- was held back, or whose id is not a UUID, stays in legacy.
INSERT INTO contributions (id, workspace_id, amount_cents, months, status, provider, provider_ref, created_by, created_at, paid_at)
SELECT etl_uuid(c.id), w.id, c.amount, c.months, c.status,
       CASE WHEN lower(c.provider) IN ('payssion', 'manual') THEN lower(c.provider) ELSE 'manual' END,
       c.provider_ref, u.id, c.created_at,
       CASE WHEN c.status = 'paid' THEN COALESCE(c.paid_at, c.created_at) END
FROM legacy.contributions c
JOIN workspaces w ON w.id = etl_uuid(c.workspace_id)
LEFT JOIN users u ON u.id = etl_uuid(c.created_by)
WHERE etl_uuid(c.id) IS NOT NULL;
