-- +goose Up
-- The cover of a project card: the name of one of the pictures the app offers; empty means the app picks one from the
-- project's code.
ALTER TABLE projects ADD COLUMN cover text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE projects DROP COLUMN cover;
