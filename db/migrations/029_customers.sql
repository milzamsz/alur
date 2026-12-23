-- +goose Up
-- Customers of a workspace, and what they asked for: a request names one work item or one module, in the
-- customer's words. A request follows its work item when the item moves to another project, so it carries
-- no project of its own; the project is found through the item or the module.
ALTER TABLE modules ADD CONSTRAINT modules_workspace_id_key UNIQUE (workspace_id, id);

CREATE TABLE customers (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name         text NOT NULL,
    domain       text NOT NULL DEFAULT '',
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, id)
);
CREATE UNIQUE INDEX customers_name_idx ON customers (workspace_id, lower(name));

CREATE TABLE customer_requests (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    customer_id  uuid NOT NULL,
    work_item_id uuid,
    module_id    uuid,
    body         text NOT NULL DEFAULT '',
    source       text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'form', 'email', 'slack', 'api', 'import')),
    important    boolean NOT NULL DEFAULT false,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, module_id) REFERENCES modules (workspace_id, id) ON DELETE CASCADE,
    CHECK ((work_item_id IS NOT NULL) <> (module_id IS NOT NULL))
);
CREATE INDEX customer_requests_customer_idx ON customer_requests (customer_id, created_at DESC);
CREATE INDEX customer_requests_item_idx ON customer_requests (work_item_id) WHERE work_item_id IS NOT NULL;
CREATE INDEX customer_requests_module_idx ON customer_requests (module_id) WHERE module_id IS NOT NULL;

-- +goose Down
DROP TABLE customer_requests;
DROP TABLE customers;
ALTER TABLE modules DROP CONSTRAINT modules_workspace_id_key;
