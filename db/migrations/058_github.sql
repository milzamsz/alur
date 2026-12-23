-- +goose Up
-- GitHub: a repository webhook points at an address with a token in it and signs what it sends with a secret.
-- A pull request that names a work item (ALUR-12 in its title, branch or text) is kept against it with its state.
CREATE TABLE github_integrations (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    token        text NOT NULL UNIQUE,
    secret       text NOT NULL,
    enabled      boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE github_pull_requests (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    work_item_id uuid NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    repository   text NOT NULL,
    number       integer NOT NULL,
    title        text NOT NULL,
    url          text NOT NULL,
    author       text NOT NULL DEFAULT '',
    state        text NOT NULL CHECK (state IN ('open', 'closed', 'merged')),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (work_item_id, repository, number)
);
CREATE INDEX github_pull_requests_item_idx ON github_pull_requests (work_item_id);

-- +goose Down
DROP TABLE github_pull_requests;
DROP TABLE github_integrations;
