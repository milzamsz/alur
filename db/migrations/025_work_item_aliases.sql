-- +goose Up
-- A work item that moves to another project gets the next number there. Its old identifier
-- (project and number) keeps pointing at it, so links and notes that name ALUR-12 still work.
CREATE TABLE work_item_aliases (
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,   -- the project it used to live in
    sequence     integer NOT NULL, -- the number it had there
    work_item_id uuid NOT NULL,
    moved_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, sequence),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX work_item_aliases_item_idx ON work_item_aliases (work_item_id);

-- +goose Down
DROP TABLE work_item_aliases;
