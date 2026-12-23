-- +goose Up
-- A pending invitation to join a workspace. grants lists project roles to give on
-- accept, which is how a guest is invited straight into one project.
CREATE TABLE workspace_invitations (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    email        citext NOT NULL,
    role         text NOT NULL CHECK (role IN ('admin', 'member', 'guest')),
    grants       jsonb NOT NULL DEFAULT '[]',
    token_hash   bytea NOT NULL UNIQUE,
    invited_by   uuid NOT NULL REFERENCES users(id),
    expires_at   timestamptz NOT NULL,
    accepted_at  timestamptz,
    revoked_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
-- One live invitation per person and workspace.
CREATE UNIQUE INDEX workspace_invitations_pending_idx ON workspace_invitations (workspace_id, email)
    WHERE accepted_at IS NULL AND revoked_at IS NULL;

-- +goose Down
DROP TABLE workspace_invitations;
