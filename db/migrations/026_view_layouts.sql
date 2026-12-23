-- +goose Up
-- Saved views can also use the calendar and the timeline.
ALTER TABLE views DROP CONSTRAINT views_layout_check;
ALTER TABLE views ADD CONSTRAINT views_layout_check CHECK (layout IN ('list', 'board', 'table', 'calendar', 'timeline'));

-- +goose Down
UPDATE views SET layout = 'list' WHERE layout IN ('calendar', 'timeline');
ALTER TABLE views DROP CONSTRAINT views_layout_check;
ALTER TABLE views ADD CONSTRAINT views_layout_check CHECK (layout IN ('list', 'board', 'table'));
