-- +goose Up
-- Files dropped into an editor are embedded: the text holds their content URL, and removing the link from a saved text
-- removes the file (see the reconciliation in the work-items and knowledge services). A plain file added with the
-- Files button is not embedded and is never removed by a text edit. seen_in_text_at is set the first time a saved
-- text references the file; an embedded file that was never seen (an abandoned draft) is left alone.
ALTER TABLE attachments ADD COLUMN embedded boolean NOT NULL DEFAULT false;
ALTER TABLE attachments ADD COLUMN seen_in_text_at timestamptz;
ALTER TABLE page_files ADD COLUMN embedded boolean NOT NULL DEFAULT false;
ALTER TABLE page_files ADD COLUMN seen_in_text_at timestamptz;

-- +goose Down
ALTER TABLE page_files DROP COLUMN seen_in_text_at;
ALTER TABLE page_files DROP COLUMN embedded;
ALTER TABLE attachments DROP COLUMN seen_in_text_at;
ALTER TABLE attachments DROP COLUMN embedded;
