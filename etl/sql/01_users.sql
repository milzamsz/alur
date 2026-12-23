-- step: users
-- source: SELECT count(*) FROM legacy.users
-- Passwords are not migrated (v2 has none). Addresses are lower-cased; two accounts that
-- differ only in case collapse to the oldest one.
INSERT INTO users (id, email, name, avatar_url, created_at, updated_at)
SELECT DISTINCT ON (lower(u.email)) etl_uuid(u.id), lower(u.email), COALESCE(u.name, ''), '', u.created_at, COALESCE(u.updated_at, u.created_at)
FROM legacy.users u
WHERE etl_uuid(u.id) IS NOT NULL AND position('@' IN u.email) > 1 AND length(u.email) <= 254
ORDER BY lower(u.email), u.created_at, u.id;
