-- +goose Up
-- A work item someone started and did not finish. Private to its author: nobody else reads or changes it. The
-- fields of the form that are not the title or text (state, priority, people, dates, labels, parent, cycle,
-- module) are kept as they were chosen, in data; they are checked when the draft is published, not here.
CREATE TABLE work_item_drafts (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    owner_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    project_id   uuid REFERENCES projects(id) ON DELETE SET NULL,
    title        text NOT NULL DEFAULT '',
    description  text NOT NULL DEFAULT '',
    data         jsonb NOT NULL DEFAULT '{}',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX work_item_drafts_owner_idx ON work_item_drafts (workspace_id, owner_id, updated_at DESC);

-- +goose Down
DROP TABLE work_item_drafts;
