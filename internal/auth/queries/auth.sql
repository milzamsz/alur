-- name: UpsertUserByEmail :one
INSERT INTO users (id, email) VALUES ($1, $2)
ON CONFLICT (email) DO UPDATE SET updated_at = now()
RETURNING id, email, name, avatar_url, disabled_at;

-- name: GetUser :one
SELECT id, email, name, avatar_url, disabled_at FROM users WHERE id = $1;

-- name: InsertMagicLink :exec
INSERT INTO magic_links (id, email, token_hash, expires_at) VALUES ($1, $2, $3, $4);

-- name: CountRecentMagicLinks :one
SELECT count(*) FROM magic_links WHERE email = $1 AND created_at > $2;

-- name: ConsumeMagicLink :one
-- Marks the link used exactly once; a second call returns no row.
UPDATE magic_links SET used_at = now()
WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()
RETURNING email;

-- name: InsertSession :exec
INSERT INTO sessions (id, user_id, token_hash, expires_at, user_agent, mfa) VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetSessionUser :one
SELECT u.id, u.email, u.name, u.avatar_url, u.disabled_at, s.id AS session_id, s.mfa
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now();

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: LinkIdentity :exec
INSERT INTO auth_identities (id, user_id, provider, subject, email, issuer) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (provider, subject) DO NOTHING;

-- name: FindUserByIdentity :one
SELECT user_id, issuer FROM auth_identities WHERE provider = $1 AND subject = $2;

-- name: InsertOAuthState :exec
INSERT INTO oauth_states (state_hash, cookie_hash, provider, verifier, nonce, expires_at) VALUES ($1, $2, $3, $4, $5, $6);

-- name: ConsumeOAuthState :one
-- Marks the state used exactly once and only for the browser that started it.
UPDATE oauth_states SET used_at = now()
WHERE state_hash = $1 AND cookie_hash = $2 AND provider = $3 AND used_at IS NULL AND expires_at > now()
RETURNING verifier, nonce;

-- name: GetUserByEmail :one
SELECT id, email, name, avatar_url, disabled_at FROM users WHERE email = $1;

-- name: InsertIdentityLinkRequest :exec
INSERT INTO identity_link_requests (token_hash, user_id, provider, subject, issuer, email, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: CountRecentIdentityLinkRequests :one
SELECT COUNT(*)::int FROM identity_link_requests WHERE user_id = $1 AND created_at > $2;

-- name: ConsumeIdentityLinkRequest :one
-- Used exactly once, and only before it expires.
UPDATE identity_link_requests SET used_at = now()
WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()
RETURNING user_id, provider, subject, issuer, email;

-- name: InsertNewUser :one
-- Creates the person only if nobody has this address yet: an address that exists is never taken over.
INSERT INTO users (id, email) VALUES ($1, $2) ON CONFLICT (email) DO NOTHING RETURNING id;

-- name: HasAccountOrInvitation :one
SELECT (EXISTS (SELECT 1 FROM users u WHERE u.email = $1)
  OR EXISTS (SELECT 1 FROM workspace_invitations i WHERE i.email = $1 AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()))::boolean AS allowed;
