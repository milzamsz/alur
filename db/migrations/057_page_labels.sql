-- +goose Up
-- Labels on wiki pages, to find pages by topic.
CREATE TABLE page_labels (
    page_id      uuid NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    label        text NOT NULL,
    PRIMARY KEY (page_id, label)
);
CREATE INDEX page_labels_workspace_idx ON page_labels (workspace_id, lower(label));

-- +goose Down
DROP TABLE page_labels;
