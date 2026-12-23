-- +goose Up
CREATE TABLE labels (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    name         text NOT NULL,
    color        text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    UNIQUE (workspace_id, project_id, id)
);
CREATE UNIQUE INDEX labels_name_idx ON labels (project_id, lower(name));

-- A label can only be put on an item of its own project: both keys carry project_id.
CREATE TABLE work_item_labels (
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    work_item_id uuid NOT NULL,
    label_id     uuid NOT NULL,
    PRIMARY KEY (work_item_id, label_id),
    FOREIGN KEY (workspace_id, project_id, work_item_id) REFERENCES work_items (workspace_id, project_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, project_id, label_id) REFERENCES labels (workspace_id, project_id, id) ON DELETE CASCADE
);

CREATE TABLE comments (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    author_id    uuid NOT NULL REFERENCES users(id),
    body         text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    edited_at    timestamptz,
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX comments_item_idx ON comments (work_item_id, created_at);

-- One relation per pair of items, in either direction. "blocked_by" is stored as
-- "blocks" the other way round.
CREATE TABLE work_item_relations (
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    related_id   uuid NOT NULL,
    relation     text NOT NULL CHECK (relation IN ('blocks', 'relates_to', 'duplicates')),
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (work_item_id, related_id),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, related_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE,
    CHECK (work_item_id <> related_id)
);
CREATE UNIQUE INDEX work_item_relations_pair_idx ON work_item_relations (least(work_item_id, related_id), greatest(work_item_id, related_id));

-- +goose Down
DROP TABLE work_item_relations;
DROP TABLE comments;
DROP TABLE work_item_labels;
DROP TABLE labels;
