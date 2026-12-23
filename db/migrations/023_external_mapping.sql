-- +goose Up
-- The link between something in Alur and the same thing in another system (Product Hub, Helpdesk, a payment provider).
-- Prepared before the bridge is built (D2: the bridge is P1, after cutover) so that nothing needs reshaping then.
-- Both directions are unique: an Alur thing has one counterpart per system, and an outside thing maps to one Alur thing,
-- which is what makes "create or link" safe to repeat.
CREATE TABLE external_mapping (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    system       text NOT NULL CHECK (system ~ '^[a-z][a-z0-9_-]{1,30}$'),
    entity_type  text NOT NULL CHECK (entity_type ~ '^[a-z][a-z0-9_]{1,30}$'),
    entity_id    uuid NOT NULL,
    external_id  text NOT NULL CHECK (external_id <> '' AND length(external_id) <= 200),
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, system, entity_type, entity_id),
    UNIQUE (workspace_id, system, entity_type, external_id)
);

-- +goose Down
DROP TABLE external_mapping;
