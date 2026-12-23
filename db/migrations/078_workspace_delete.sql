-- +goose Up
-- An owner can delete a workspace for good. The product data goes with it through the foreign keys. The money records
-- are the exception: accounting outlives the product data, so a contribution keeps its row (and its workspace id)
-- after the workspace is gone, and the funding date, which is only derived from them, is dropped with the workspace.
ALTER TABLE contributions DROP CONSTRAINT contributions_workspace_id_fkey;
ALTER TABLE workspace_funding DROP CONSTRAINT workspace_funding_workspace_id_fkey;
ALTER TABLE workspace_funding ADD CONSTRAINT workspace_funding_workspace_id_fkey
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE workspace_funding DROP CONSTRAINT workspace_funding_workspace_id_fkey;
ALTER TABLE workspace_funding ADD CONSTRAINT workspace_funding_workspace_id_fkey
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE RESTRICT;
ALTER TABLE contributions ADD CONSTRAINT contributions_workspace_id_fkey
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE RESTRICT;
