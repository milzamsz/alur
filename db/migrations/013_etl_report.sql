-- +goose Up
-- What the v1 to v2 data migration did, step by step. Counts only, never content.
CREATE TABLE etl_report (
    step     text PRIMARY KEY,
    source   integer NOT NULL,
    migrated integer NOT NULL,
    skipped  integer NOT NULL,
    repaired integer NOT NULL DEFAULT 0,
    ran_at   timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE etl_report;
