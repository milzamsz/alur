-- +goose Up
-- The v2 schema targets PostgreSQL 19. Refuse anything older, even when this file is run by hand.
-- +goose StatementBegin
DO $$
BEGIN
    IF current_setting('server_version_num')::int < 190000 THEN
        RAISE EXCEPTION 'Alur v2 needs PostgreSQL 19 or newer, this is %', version();
    END IF;
END $$;
-- +goose StatementEnd

-- Alur v2 baseline: identity, tenancy and projects.
-- Every tenant-owned table carries workspace_id and references its parent through
-- a composite (workspace_id, id) key, so a row can never point into another workspace.

CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE users (
    id          uuid PRIMARY KEY,
    email       citext NOT NULL UNIQUE,
    name        text NOT NULL DEFAULT '',
    avatar_url  text NOT NULL DEFAULT '',
    disabled_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- Sign-in through Google or GitHub. There are no passwords in v2.
CREATE TABLE auth_identities (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider   text NOT NULL CHECK (provider IN ('google', 'github')),
    subject    text NOT NULL,
    email      citext NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, subject)
);

CREATE TABLE magic_links (
    id         uuid PRIMARY KEY,
    email      citext NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX magic_links_email_idx ON magic_links (email, created_at DESC);

CREATE TABLE sessions (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   bytea NOT NULL UNIQUE,
    expires_at   timestamptz NOT NULL,
    user_agent   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_idx ON sessions (user_id);

CREATE TABLE workspaces (
    id         uuid PRIMARY KEY,
    slug       citext NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}$'),
    name       text NOT NULL,
    created_by uuid NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- A guest belongs to the workspace only so that project grants have an owner.
-- A guest sees nothing without a project_members row.
CREATE TABLE workspace_members (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role         text NOT NULL CHECK (role IN ('owner', 'admin', 'member', 'guest')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX workspace_members_user_idx ON workspace_members (user_id);

CREATE TABLE projects (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    identifier   text NOT NULL CHECK (identifier ~ '^[A-Z0-9]{1,10}$'),
    name         text NOT NULL,
    description  text NOT NULL DEFAULT '',
    icon         text NOT NULL DEFAULT '',
    visibility   text NOT NULL DEFAULT 'public' CHECK (visibility IN ('public', 'private')),
    lead_id      uuid REFERENCES users(id),
    -- Which optional features are on, e.g. {"cycles":true,"modules":false}.
    features     jsonb NOT NULL DEFAULT '{"views":true,"pages":true,"cycles":false,"modules":false,"intake":false}',
    -- Display names for built-in features, e.g. {"cycles":"Sprint"}.
    feature_labels jsonb NOT NULL DEFAULT '{}',
    archived_at  timestamptz,
    created_by   uuid NOT NULL REFERENCES users(id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, id),
    UNIQUE (workspace_id, identifier)
);

-- Old identifiers keep resolving after a project code changes (links, GitHub, text).
CREATE TABLE project_identifier_aliases (
    workspace_id uuid NOT NULL,
    identifier   text NOT NULL,
    project_id   uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, identifier),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);

-- Per-project roles. Guests get viewer, commenter or editor here.
CREATE TABLE project_members (
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role         text NOT NULL CHECK (role IN ('admin', 'member', 'editor', 'commenter', 'viewer')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, user_id),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX project_members_user_idx ON project_members (user_id);

CREATE TABLE states (
    id           uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    name         text NOT NULL,
    state_group  text NOT NULL CHECK (state_group IN ('backlog', 'unstarted', 'started', 'completed', 'cancelled')),
    color        text NOT NULL DEFAULT '',
    sequence     integer NOT NULL DEFAULT 0,
    is_default   boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    UNIQUE (workspace_id, id)
);
CREATE UNIQUE INDEX states_name_idx ON states (project_id, lower(name));
-- One default state per project, enforced by the database.
CREATE UNIQUE INDEX states_one_default_idx ON states (project_id) WHERE is_default;

-- +goose Down
DROP TABLE states;
DROP TABLE project_members;
DROP TABLE project_identifier_aliases;
DROP TABLE projects;
DROP TABLE workspace_members;
DROP TABLE workspaces;
DROP TABLE sessions;
DROP TABLE magic_links;
DROP TABLE auth_identities;
DROP TABLE users;
