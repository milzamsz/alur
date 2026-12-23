-- +goose Up
-- Whether a session began with more than one factor, as the identity provider says in the id_token (amr). Operators of the
-- platform may be asked for it. A session made by a magic link never has it.
ALTER TABLE sessions ADD COLUMN mfa boolean NOT NULL DEFAULT false;

-- What operators did outside any workspace, and every time the second factor was set aside in an emergency. Kept apart from
-- the workspace audit because it belongs to no workspace.
CREATE TABLE operator_audit (
    id         uuid PRIMARY KEY,
    actor_id   uuid REFERENCES users(id) ON DELETE SET NULL,
    action     text NOT NULL,
    detail     jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX operator_audit_created_idx ON operator_audit (created_at DESC);

-- +goose Down
DROP TABLE operator_audit;
ALTER TABLE sessions DROP COLUMN mfa;
