-- +goose Up
-- Sign-in through any OpenID Connect provider (Casdoor is the identity provider of Alur), with a nonce bound to each
-- attempt, and no account is linked to a new identity by e-mail address alone.

-- The nonce travels to the provider and must come back inside the signed id_token.
ALTER TABLE oauth_states ADD COLUMN nonce text NOT NULL DEFAULT '';
ALTER TABLE oauth_states DROP CONSTRAINT oauth_states_provider_check;
ALTER TABLE oauth_states ADD CONSTRAINT oauth_states_provider_check CHECK (provider ~ '^[a-z][a-z0-9_-]{1,30}$');

ALTER TABLE auth_identities DROP CONSTRAINT auth_identities_provider_check;
ALTER TABLE auth_identities ADD CONSTRAINT auth_identities_provider_check CHECK (provider ~ '^[a-z][a-z0-9_-]{1,30}$');
-- Who issued the identity, kept so a provider name that later points at another issuer is noticed.
ALTER TABLE auth_identities ADD COLUMN issuer text NOT NULL DEFAULT '';

-- A person who signs in with an identity that is new to us, under an address that already has an account, is not signed
-- in as that account: the address is asked to confirm, and only the one-time token sent to it links the identity.
CREATE TABLE identity_link_requests (
    token_hash bytea PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider   text NOT NULL,
    subject    text NOT NULL,
    issuer     text NOT NULL DEFAULT '',
    email      citext NOT NULL,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX identity_link_requests_user_idx ON identity_link_requests (user_id, created_at DESC);

-- +goose Down
DROP TABLE identity_link_requests;
ALTER TABLE auth_identities DROP COLUMN issuer;
ALTER TABLE auth_identities DROP CONSTRAINT auth_identities_provider_check;
ALTER TABLE auth_identities ADD CONSTRAINT auth_identities_provider_check CHECK (provider IN ('google', 'github'));
ALTER TABLE oauth_states DROP CONSTRAINT oauth_states_provider_check;
ALTER TABLE oauth_states ADD CONSTRAINT oauth_states_provider_check CHECK (provider IN ('google', 'github'));
ALTER TABLE oauth_states DROP COLUMN nonce;
