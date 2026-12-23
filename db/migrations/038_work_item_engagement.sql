-- +goose Up
-- Who follows a work item (they hear about its comments), the links kept on it, and what has changed on it.

CREATE TABLE work_item_subscribers (
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (work_item_id, user_id),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX work_item_subscribers_user_idx ON work_item_subscribers (user_id);

CREATE TABLE work_item_links (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    title        text NOT NULL,
    url          text NOT NULL CHECK (url ~ '^https?://' AND length(url) <= 2000),
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX work_item_links_item_idx ON work_item_links (work_item_id, created_at);

-- One row per field that changed, written in the same transaction as the change. old_value and new_value are what
-- a person would read ("In Progress", "2026-12-01"); for people they are user ids, shown as names when read.
CREATE TABLE work_item_activity (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    actor_id     uuid REFERENCES users(id) ON DELETE SET NULL,
    field        text NOT NULL,
    old_value    text NOT NULL DEFAULT '',
    new_value    text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX work_item_activity_item_idx ON work_item_activity (work_item_id, created_at DESC, id DESC);

-- +goose Down
DROP TABLE work_item_activity;
DROP TABLE work_item_links;
DROP TABLE work_item_subscribers;
