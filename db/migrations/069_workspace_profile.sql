-- +goose Up
-- What a workspace says about itself besides its name: the time zone its people mostly work in, and how big the company is.
ALTER TABLE workspaces ADD COLUMN timezone text NOT NULL DEFAULT 'UTC';
ALTER TABLE workspaces ADD COLUMN company_size text NOT NULL DEFAULT '' CHECK (company_size IN ('', 'just-me', '2-10', '11-50', '51-200', '201-500', '500+'));

-- +goose Down
ALTER TABLE workspaces DROP COLUMN company_size;
ALTER TABLE workspaces DROP COLUMN timezone;
