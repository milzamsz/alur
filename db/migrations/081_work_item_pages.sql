-- +goose Up
-- A page kept on a work item is a real link between the two, not a web address that happens to look like one. Removing the
-- link (or either end) never removes content: the cascade only deletes the link row.

CREATE TABLE work_item_pages (
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    page_id      uuid NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (work_item_id, page_id),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX work_item_pages_page_idx ON work_item_pages (page_id);

-- Pages that people kept as links before (a link ending in /projects/<code>/pages?page=<id> or /wiki?page=<id>) become real
-- links when the page exists in the same workspace. The old link rows stay, so a rollback loses nothing.
INSERT INTO work_item_pages (workspace_id, work_item_id, page_id, created_by, created_at)
SELECT DISTINCT ON (l.work_item_id, p.id) l.workspace_id, l.work_item_id, p.id, l.created_by, l.created_at
  FROM work_item_links l
  JOIN pages p ON p.workspace_id = l.workspace_id
              AND p.id = substring(l.url from '/(?:projects/[^/?#]+/pages|wiki)\?page=([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})')::uuid
 WHERE l.url ~ '/(projects/[^/?#]+/pages|wiki)\?page=[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}'
 ORDER BY l.work_item_id, p.id, l.created_at
ON CONFLICT DO NOTHING;

-- +goose Down
DROP TABLE work_item_pages;
