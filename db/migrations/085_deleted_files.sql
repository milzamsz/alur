-- +goose Up
-- The bucket keys of files whose row is gone, waiting for the worker to delete the object. The triggers catch every way a
-- row can go, cascades included, in the transaction that deletes it. There is no workspace id and no foreign key: an
-- entry has to outlive the workspace.
CREATE TABLE deleted_files (
    object_key text PRIMARY KEY,
    deleted_at timestamptz NOT NULL DEFAULT clock_timestamp() -- not now(): a long transaction would shorten the wait
);

-- The worker looks up every key in the three file tables before it deletes; the other two have a unique index on it.
CREATE INDEX ai_attachments_object_key_idx ON ai_attachments (object_key);

-- +goose StatementBegin
CREATE FUNCTION remember_deleted_files() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO deleted_files (object_key) SELECT DISTINCT object_key FROM gone
    ON CONFLICT (object_key) DO UPDATE SET deleted_at = EXCLUDED.deleted_at;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER attachments_deleted AFTER DELETE ON attachments
    REFERENCING OLD TABLE AS gone FOR EACH STATEMENT EXECUTE FUNCTION remember_deleted_files();
CREATE TRIGGER page_files_deleted AFTER DELETE ON page_files
    REFERENCING OLD TABLE AS gone FOR EACH STATEMENT EXECUTE FUNCTION remember_deleted_files();
CREATE TRIGGER ai_attachments_deleted AFTER DELETE ON ai_attachments
    REFERENCING OLD TABLE AS gone FOR EACH STATEMENT EXECUTE FUNCTION remember_deleted_files();

-- +goose Down
DROP TRIGGER ai_attachments_deleted ON ai_attachments;
DROP TRIGGER page_files_deleted ON page_files;
DROP TRIGGER attachments_deleted ON attachments;
DROP FUNCTION remember_deleted_files();
DROP INDEX ai_attachments_object_key_idx;
DROP TABLE deleted_files;
