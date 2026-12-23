-- +goose Up
-- The layout work items open in when a link names none: set by a project admin.
ALTER TABLE projects ADD COLUMN default_layout text NOT NULL DEFAULT 'list'
    CHECK (default_layout IN ('list', 'board', 'table', 'calendar', 'timeline'));

-- +goose Down
ALTER TABLE projects DROP COLUMN default_layout;
