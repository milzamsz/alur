-- +goose Up
-- Acceptance criteria: a checklist that says when a work item is done. It is advice, not a gate: nothing about the item's
-- state depends on it.

CREATE TABLE work_item_criteria (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    text         text NOT NULL CHECK (char_length(text) BETWEEN 1 AND 500),
    position     int NOT NULL,
    done         boolean NOT NULL DEFAULT false,
    done_by      uuid REFERENCES users(id),
    done_at      timestamptz,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX work_item_criteria_item_idx ON work_item_criteria (work_item_id, position);

-- +goose Down
DROP TABLE work_item_criteria;
