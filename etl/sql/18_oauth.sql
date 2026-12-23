-- step: oauth_clients
-- source: SELECT count(*) FROM legacy.oauth_clients
-- Connectors (Claude, ChatGPT) stay connected: clients, live access tokens and live refresh tokens move over
-- with the same hashes. A grant ends if its person is no longer in the workspace.
INSERT INTO oauth_clients (client_id, name, redirect_uris, created_at)
SELECT c.id, left(c.name, 80), ARRAY(SELECT jsonb_array_elements_text(c.redirect_uris::jsonb)), c.created_at
FROM legacy.oauth_clients c
WHERE jsonb_typeof(c.redirect_uris::jsonb) = 'array' AND jsonb_array_length(c.redirect_uris::jsonb) BETWEEN 1 AND 10;
