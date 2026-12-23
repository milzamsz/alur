-- +goose Up
-- A person's approval of one exact action that an AI agent asked for through MCP.
--
-- The agent calls a sensitive tool, is refused with a link, a human approves in the signed-in app, and the
-- agent repeats the same call, which then runs once. The approval is bound to who (user and workspace),
-- what (tool) and exactly how (a hash of the arguments); it expires, and it can be used once. The model
-- cannot approve its own request: approving needs a cookie session, never a token.
CREATE TABLE mcp_approvals (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_id     uuid,            -- the token that asked, shown to the person; not part of the binding, because an OAuth token is replaced when it refreshes
    tool         text NOT NULL,
    args_hash    bytea NOT NULL,  -- sha256 over the tool name and the canonical arguments
    summary      text NOT NULL,   -- what the server says the action is, in words; the person approves this, not the agent's description
    args         jsonb NOT NULL,
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'denied', 'used')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    decided_at   timestamptz,
    used_at      timestamptz
);
-- One live request per exact call: asking again while it waits shows the same one.
CREATE UNIQUE INDEX mcp_approvals_live_idx ON mcp_approvals (workspace_id, user_id, tool, args_hash) WHERE status IN ('pending', 'approved');
CREATE INDEX mcp_approvals_user_idx ON mcp_approvals (user_id, status, created_at DESC);

-- +goose Down
DROP TABLE mcp_approvals;
