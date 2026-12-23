-- +goose Up
-- Time tracking: a person logs minutes against a work item on a day. Turned on per project (the "time" feature).
CREATE TABLE worklogs (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    user_id      uuid NOT NULL REFERENCES users(id),
    minutes      integer NOT NULL CHECK (minutes BETWEEN 1 AND 1440),
    worked_on    date NOT NULL,
    note         text NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX worklogs_item_idx ON worklogs (work_item_id, worked_on DESC, created_at DESC);
CREATE INDEX worklogs_day_idx ON worklogs (workspace_id, worked_on);

-- +goose Down
DROP TABLE worklogs;
