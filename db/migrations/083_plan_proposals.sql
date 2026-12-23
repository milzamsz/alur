-- +goose Up
-- Plan proposals: an outside agent (over MCP) proposes a set of bounded, non-destructive changes to one project, and a
-- person previews, selects and applies them in the app. Proposing writes only this row; applying runs the selected
-- operations in one transaction under the approving person's name.

CREATE TABLE plan_proposals (
    id            uuid PRIMARY KEY,
    workspace_id  uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    project_id    uuid NOT NULL,
    created_by    uuid NOT NULL REFERENCES users (id),       -- the user of the token that proposed it
    token_id      uuid,                                      -- that token; not a foreign key, an OAuth token is replaced when it refreshes
    title         text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    source_idea   text NOT NULL DEFAULT '' CHECK (char_length(source_idea) <= 20000),
    summary       text NOT NULL DEFAULT '' CHECK (char_length(summary) <= 20000),
    assumptions   jsonb NOT NULL DEFAULT '[]',
    payload       jsonb NOT NULL CHECK (octet_length(payload::text) <= 262144),   -- {new_labels, operations}, validated
    status        text NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed', 'applied', 'rejected')),
    base          jsonb NOT NULL DEFAULT '{}',               -- identifier -> updated_at of each existing target at proposal time
    result        jsonb,                                     -- {applied: [...], skipped: [...]} once applied
    decided_by    uuid REFERENCES users (id),
    decided_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX plan_proposals_project_idx ON plan_proposals (workspace_id, project_id, status, created_at DESC);

-- +goose Down
DROP TABLE plan_proposals;
