-- +goose Up
-- One row per sign-in attempt through Google or GitHub. The state is single use,
-- short lived and bound to the browser that started it by a cookie.
CREATE TABLE oauth_states (
    state_hash  bytea PRIMARY KEY,
    cookie_hash bytea NOT NULL,
    provider    text NOT NULL CHECK (provider IN ('google', 'github')),
    verifier    text NOT NULL,
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE oauth_states;
