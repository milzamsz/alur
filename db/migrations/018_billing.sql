-- +goose Up
-- Funding ("urunan"): workspaces chip in toward one monthly target. Every amount is an integer count of
-- US cents; there are no floating point amounts anywhere in this schema.

CREATE TABLE funding_periods (
    month               date PRIMARY KEY CHECK (month = date_trunc('month', month)::date),
    cost_infra_cents    bigint NOT NULL DEFAULT 0 CHECK (cost_infra_cents >= 0),
    cost_people_cents   bigint NOT NULL DEFAULT 0 CHECK (cost_people_cents >= 0),
    cost_support_cents  bigint NOT NULL DEFAULT 0 CHECK (cost_support_cents >= 0),
    -- What the month before handed over: a shortfall is positive, a surplus negative.
    carry_in_cents      bigint NOT NULL DEFAULT 0,
    missed_streak       int NOT NULL DEFAULT 0 CHECK (missed_streak >= 0),
    updated_by          uuid REFERENCES users(id),
    updated_at          timestamptz NOT NULL DEFAULT now()
);

-- Money records are never deleted with their workspace: accounting outlives the product data.
CREATE TABLE contributions (
    id            uuid PRIMARY KEY,
    workspace_id  uuid NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
    amount_cents  bigint NOT NULL CHECK (amount_cents > 0),
    months        int NOT NULL CHECK (months BETWEEN 1 AND 24),
    currency      text NOT NULL DEFAULT 'USD' CHECK (currency = 'USD'),
    status        text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'failed', 'refunded')),
    provider      text NOT NULL CHECK (provider IN ('payssion', 'manual')),
    provider_ref  text NOT NULL DEFAULT '',
    created_by    uuid REFERENCES users(id),
    settled_by    uuid REFERENCES users(id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    paid_at       timestamptz,
    refunded_at   timestamptz,
    CHECK ((status IN ('paid', 'refunded')) = (paid_at IS NOT NULL)),
    CHECK ((status = 'refunded') = (refunded_at IS NOT NULL))
);
CREATE INDEX contributions_workspace_idx ON contributions (workspace_id, created_at DESC);
CREATE INDEX contributions_pending_idx ON contributions (created_at) WHERE status = 'pending';
CREATE INDEX contributions_paid_idx ON contributions (paid_at) WHERE status = 'paid';

-- Until when a workspace has paid, as a date.
CREATE TABLE workspace_funding (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE RESTRICT,
    paid_until   date NOT NULL
);

-- Every notification that a provider (or an operator) made about a payment, once. The unique key is what makes
-- a repeated notification a no-op. Rows are never changed or removed.
CREATE TABLE payment_events (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider        text NOT NULL,
    event_key       text NOT NULL,
    contribution_id uuid REFERENCES contributions(id) ON DELETE RESTRICT,
    state           text NOT NULL,
    amount_cents    bigint NOT NULL,
    outcome         text NOT NULL,
    received_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, event_key)
);

-- +goose StatementBegin
CREATE FUNCTION payment_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'payment_events is append-only';
END $$;
-- +goose StatementEnd
CREATE TRIGGER payment_events_append_only BEFORE UPDATE OR DELETE ON payment_events
    FOR EACH ROW EXECUTE FUNCTION payment_events_append_only();
CREATE TRIGGER payment_events_no_truncate BEFORE TRUNCATE ON payment_events
    FOR EACH STATEMENT EXECUTE FUNCTION payment_events_append_only();

-- +goose Down
DROP TABLE payment_events;
DROP FUNCTION payment_events_append_only();
DROP TABLE workspace_funding;
DROP TABLE contributions;
DROP TABLE funding_periods;
