-- +goose Up
-- The mark a workspace wears in the switcher: one emoji (or nothing) on a color from a short list the app draws itself.
ALTER TABLE workspaces ADD COLUMN logo_emoji text NOT NULL DEFAULT '' CHECK (char_length(logo_emoji) <= 16);
ALTER TABLE workspaces ADD COLUMN logo_color text NOT NULL DEFAULT '' CHECK (logo_color IN ('', 'teal', 'blue', 'violet', 'rose', 'amber', 'slate'));

-- +goose Down
ALTER TABLE workspaces DROP COLUMN logo_color;
ALTER TABLE workspaces DROP COLUMN logo_emoji;
