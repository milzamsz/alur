-- +goose Up
-- Intake is where requests wait before they are work: from a public form or typed in by a person. A request is
-- accepted into the project (and becomes a work item), declined, marked as a duplicate of a work item, or put aside.
CREATE TABLE intake_settings (
    project_id     uuid PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    workspace_id   uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    token          text NOT NULL UNIQUE,
    public_enabled boolean NOT NULL DEFAULT false
);

CREATE TABLE intake_requests (
    id              uuid PRIMARY KEY,
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    project_id      uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title           text NOT NULL,
    description     text NOT NULL DEFAULT '',
    requester_name  text NOT NULL DEFAULT '',
    requester_email text NOT NULL DEFAULT '',
    source          text NOT NULL CHECK (source IN ('form', 'manual')),
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'declined', 'duplicate')),
    snoozed_until   timestamptz,
    work_item_id    uuid REFERENCES work_items(id) ON DELETE SET NULL,
    decided_by      uuid REFERENCES users(id) ON DELETE SET NULL,
    decided_at      timestamptz,
    decision_note   text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX intake_requests_project_idx ON intake_requests (project_id, status, created_at DESC);

-- +goose Down
DROP TABLE intake_requests;
DROP TABLE intake_settings;
