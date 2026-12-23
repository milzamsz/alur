-- +goose Up
-- An agent can be described, and told what sets it in motion: a mention of its name in a comment, a work item being
-- created, or a schedule. Each time it runs, the result is kept as a run that owners and admins can read. A run only
-- ever writes text; it changes nothing in the work.
ALTER TABLE ai_agents ADD COLUMN description text NOT NULL DEFAULT '' CHECK (length(description) <= 300);
ALTER TABLE ai_agents ADD COLUMN triggers jsonb NOT NULL DEFAULT '[]';

CREATE TABLE ai_agent_runs (
    id            uuid PRIMARY KEY,
    workspace_id  uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id      uuid NOT NULL REFERENCES ai_agents(id) ON DELETE CASCADE,
    trigger       text NOT NULL CHECK (trigger IN ('mention', 'item_created', 'schedule', 'manual')),
    event_id      uuid,
    subject_label text NOT NULL DEFAULT '',
    subject_id    uuid,
    output        text NOT NULL DEFAULT '',
    error         text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_agent_runs_agent_idx ON ai_agent_runs (agent_id, created_at DESC);
-- an event delivered twice makes one run
CREATE UNIQUE INDEX ai_agent_runs_event_idx ON ai_agent_runs (agent_id, event_id) WHERE event_id IS NOT NULL;

-- +goose Down
DROP TABLE ai_agent_runs;
ALTER TABLE ai_agents DROP COLUMN triggers;
ALTER TABLE ai_agents DROP COLUMN description;
