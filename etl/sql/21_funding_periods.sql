-- step: funding_periods
-- source: SELECT count(*) FROM legacy.funding_periods
-- repaired: SELECT count(*) FROM legacy.funding_periods WHERE month <> date_trunc('month', month)::date OR cost_infra < 0 OR cost_people < 0 OR cost_support < 0 OR missed_streak < 0
-- Amounts were already whole US cents in v1 and stay as they are. A month that is not the first day is moved to it,
-- and when two rows then name the same month the one updated last is kept. A negative cost or streak becomes 0.
INSERT INTO funding_periods (month, cost_infra_cents, cost_people_cents, cost_support_cents, carry_in_cents, missed_streak, updated_at)
SELECT DISTINCT ON (date_trunc('month', f.month)::date)
       date_trunc('month', f.month)::date, GREATEST(f.cost_infra, 0), GREATEST(f.cost_people, 0), GREATEST(f.cost_support, 0),
       f.carry_in, GREATEST(f.missed_streak, 0), f.updated_at
FROM legacy.funding_periods f
ORDER BY date_trunc('month', f.month)::date, f.updated_at DESC;
