-- +goose Up
-- A page can be locked (read-only for everyone but its managers) and restricted (seen only by its managers and the people
-- it is shared with, each as a viewer or an editor). A page's managers are its author and the workspace's owners and admins.
ALTER TABLE pages ADD COLUMN locked boolean NOT NULL DEFAULT false;
ALTER TABLE pages ADD COLUMN restricted boolean NOT NULL DEFAULT false;

CREATE TABLE page_access (
    page_id      uuid NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL,
    user_id      uuid NOT NULL,
    role         text NOT NULL CHECK (role IN ('view', 'edit')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (page_id, user_id),
    FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE CASCADE
);

-- One answer to "may this person read (or change) this page by its sharing?", for every place that lists pages. It adds to
-- the usual rules (the project's access, guests) and never replaces them.
-- +goose StatementBegin
CREATE FUNCTION page_allows(pid uuid, uid uuid, change boolean) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT COALESCE((
        SELECT m.manager
            OR ((NOT p.restricted OR a.role IS NOT NULL)
                AND (NOT change OR (NOT p.locked AND (NOT p.restricted OR a.role = 'edit'))))
        FROM pages p
        LEFT JOIN page_access a ON a.page_id = p.id AND a.user_id = uid
        CROSS JOIN LATERAL (
            SELECT p.created_by = uid OR EXISTS (
                SELECT 1 FROM workspace_members w WHERE w.workspace_id = p.workspace_id AND w.user_id = uid AND w.role IN ('owner', 'admin')
            ) AS manager
        ) m
        WHERE p.id = pid
    ), false)
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION page_allows(uuid, uuid, boolean);
DROP TABLE page_access;
ALTER TABLE pages DROP COLUMN restricted;
ALTER TABLE pages DROP COLUMN locked;
