-- +goose Up
-- Emoji reactions on a work item and on its comments. One per person and emoji; the emoji is named
-- (thumbs_up, heart, ...) and the names are checked by the service.
CREATE TABLE work_item_reactions (
    workspace_id uuid NOT NULL,
    work_item_id uuid NOT NULL,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    emoji        text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (work_item_id, user_id, emoji),
    FOREIGN KEY (workspace_id, work_item_id) REFERENCES work_items (workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE comment_reactions (
    workspace_id uuid NOT NULL,
    comment_id   uuid NOT NULL REFERENCES comments(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    emoji        text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (comment_id, user_id, emoji)
);
CREATE INDEX comment_reactions_ws_idx ON comment_reactions (workspace_id, comment_id);

-- +goose Down
DROP TABLE comment_reactions;
DROP TABLE work_item_reactions;
