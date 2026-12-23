-- +goose Up
-- Onboarding is judged by what exists, not by what a browser says it did. These two tables hold only what cannot
-- be derived: that an owner or admin put the checklist away, and the moment a workspace first reached the outcome.

-- A person who closes the checklist does not see it again in that workspace.
CREATE TABLE onboarding_dismissals (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    dismissed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);

-- A workspace is activated when it has a project, enough work items and a colleague invited. The moment is kept the
-- first time it is seen and never changes, so archiving a project later does not undo what was achieved.
CREATE TABLE workspace_activations (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    activated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE workspace_activations;
DROP TABLE onboarding_dismissals;
