-- +goose Up
-- The rules of a workspace: who may start projects, who may invite people, whether projects may take requests from
-- a public form. A workspace that never set them has the defaults.
CREATE TABLE workspace_policies (
    workspace_id     uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    project_creation text NOT NULL DEFAULT 'members' CHECK (project_creation IN ('members', 'admins')),
    member_invites   text NOT NULL DEFAULT 'admins' CHECK (member_invites IN ('members', 'admins')),
    public_intake    boolean NOT NULL DEFAULT true,
    updated_at       timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE workspace_policies;
