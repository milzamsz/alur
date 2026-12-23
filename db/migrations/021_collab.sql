-- +goose Up
-- Collaborative editing keeps a page's live document as Yjs data, which Go stores and hands back without reading it:
-- the collaboration server (Hocuspocus) is the only thing that understands it. Updates are appended as they happen;
-- now and then the server folds them into a snapshot, and the updates it covers are deleted, so a page that is edited
-- all day does not grow without end. A page's text, versions and permissions stay where they are.

CREATE TABLE page_collab_snapshots (
    page_id      uuid PRIMARY KEY REFERENCES pages(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    state        bytea NOT NULL CHECK (octet_length(state) <= 16777216),
    -- Every update with a number up to this one is inside the snapshot.
    upto_seq     bigint NOT NULL DEFAULT 0,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE page_collab_updates (
    seq          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    page_id      uuid NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    update       bytea NOT NULL CHECK (octet_length(update) <= 1048576),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX page_collab_updates_page_idx ON page_collab_updates (page_id, seq);

-- +goose Down
DROP TABLE page_collab_updates;
DROP TABLE page_collab_snapshots;
