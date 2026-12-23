-- +goose Up
-- The time zone a project's people work in, for dates that mean a day: cycles and due dates.
ALTER TABLE projects ADD COLUMN timezone text NOT NULL DEFAULT 'UTC';

-- +goose Down
ALTER TABLE projects DROP COLUMN timezone;
