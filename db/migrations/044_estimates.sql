-- +goose Up
-- Estimates: a project can turn on a scale (points, t-shirt sizes or its own list) and give each work item a size
-- from it. A project with no row in project_estimates has estimates off. Replacing the scale clears the sizes of
-- the items that used the old one.
CREATE TABLE project_estimates (
    project_id   uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('points', 'sizes', 'custom')),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE estimate_points (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL REFERENCES project_estimates (project_id) ON DELETE CASCADE,
    label        text NOT NULL,
    value        integer NOT NULL CHECK (value >= 0),
    position     integer NOT NULL,
    UNIQUE (project_id, id)
);
CREATE UNIQUE INDEX estimate_points_label_idx ON estimate_points (project_id, lower(label));

ALTER TABLE work_items ADD COLUMN estimate_point_id uuid REFERENCES estimate_points (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE work_items DROP COLUMN estimate_point_id;
DROP TABLE estimate_points;
DROP TABLE project_estimates;
