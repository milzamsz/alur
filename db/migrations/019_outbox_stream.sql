-- +goose Up
-- Live updates read the outbox in commit order. A sequence alone is not that order: a transaction that took
-- number 5 can commit after the one that took 6, and a reader that moved past 6 would never see 5. So every
-- row also records the transaction that wrote it. A reader asks only for rows whose transaction is older than
-- the oldest one still running (the snapshot's xmin), which are all either committed or gone, and orders
-- them by (tx_id, seq).
ALTER TABLE outbox_events
    ADD COLUMN tx_id xid8 NOT NULL DEFAULT pg_current_xact_id(),
    ADD COLUMN seq   bigint GENERATED ALWAYS AS IDENTITY;
CREATE INDEX outbox_events_stream_idx ON outbox_events (tx_id, seq);

-- +goose Down
DROP INDEX outbox_events_stream_idx;
ALTER TABLE outbox_events DROP COLUMN seq, DROP COLUMN tx_id;
