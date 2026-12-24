-- name: DueFiles :many
-- Files whose row has been gone for 7 days, a page at a time in the order of their keys. in_use says that a row has the
-- key after all, so the object must stay.
SELECT d.object_key,
       (EXISTS (SELECT 1 FROM attachments a WHERE a.object_key = d.object_key)
        OR EXISTS (SELECT 1 FROM page_files p WHERE p.object_key = d.object_key)
        OR EXISTS (SELECT 1 FROM ai_attachments i WHERE i.object_key = d.object_key))::boolean AS in_use
FROM deleted_files d
WHERE d.deleted_at < now() - interval '7 days' AND d.object_key > @after
ORDER BY d.object_key
LIMIT 100;

-- name: ForgetFile :exec
-- An entry that was written again since it was read stays: its 7 days start over.
DELETE FROM deleted_files WHERE object_key = $1 AND deleted_at < now() - interval '7 days';
