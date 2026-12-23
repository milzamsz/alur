--
-- PostgreSQL database dump
--


-- Dumped from database version 19.0
-- Dumped by pg_dump version 19.0

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: legacy; Type: SCHEMA; Schema: -; Owner: -
--



--
-- Name: protect_workspace_audit_events(); Type: FUNCTION; Schema: legacy; Owner: -
--

CREATE FUNCTION legacy.protect_workspace_audit_events() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.id = OLD.id AND NEW.workspace_id = OLD.workspace_id AND NEW.action = OLD.action
            AND NEW.target_type = OLD.target_type AND NEW.target_id = OLD.target_id AND NEW.metadata = OLD.metadata
            AND NEW.created_at = OLD.created_at AND NEW.actor_user_id IS NULL THEN
            RETURN NEW;
        END IF;
        RAISE EXCEPTION 'workspace audit events cannot be changed';
    END IF;
    IF OLD.created_at < CURRENT_TIMESTAMP - INTERVAL '365 days'
        OR NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = OLD.workspace_id) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'workspace audit events are kept for a year';
END;
$$;


--
-- Name: record_work_item_state(); Type: FUNCTION; Schema: legacy; Owner: -
--

CREATE FUNCTION legacy.record_work_item_state() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' OR NEW.state_id IS DISTINCT FROM OLD.state_id THEN
        INSERT INTO work_item_state_history (work_item_id, state_id, state_group, entered_at)
        SELECT NEW.id, NEW.state_id, s.state_group,
            CASE WHEN TG_OP = 'INSERT' THEN NEW.created_at ELSE CURRENT_TIMESTAMP END
        FROM states s WHERE s.id = NEW.state_id;
    END IF;
    RETURN NULL;
END;
$$;


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: activities; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.activities (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    work_item_id text NOT NULL,
    actor_id text,
    field text NOT NULL,
    old_value text DEFAULT ''::text NOT NULL,
    new_value text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    automation text DEFAULT ''::text NOT NULL,
    workflow_bypassed boolean DEFAULT false NOT NULL
);


--
-- Name: admin_audit_events; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.admin_audit_events (
    id text NOT NULL,
    actor_user_id text,
    workspace_id text,
    action text NOT NULL,
    target_type text NOT NULL,
    target_id text NOT NULL,
    metadata text DEFAULT '{}'::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: agent_run_messages; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.agent_run_messages (
    id text NOT NULL,
    run_id text NOT NULL,
    kind text NOT NULL,
    body text NOT NULL,
    author_id text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    delivered_at timestamp with time zone,
    CONSTRAINT agent_run_messages_kind_check CHECK ((kind = ANY (ARRAY['steer'::text, 'answer'::text])))
);


--
-- Name: agent_run_steps; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.agent_run_steps (
    id bigint NOT NULL,
    run_id text NOT NULL,
    kind text NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    body text DEFAULT ''::text NOT NULL,
    author_id text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT agent_run_steps_kind_check CHECK ((kind = ANY (ARRAY['thought'::text, 'plan'::text, 'action'::text, 'tool_call'::text, 'file_change'::text, 'question'::text, 'result'::text, 'steer'::text, 'answer'::text, 'status'::text])))
);


--
-- Name: agent_run_steps_id_seq; Type: SEQUENCE; Schema: legacy; Owner: -
--

CREATE SEQUENCE legacy.agent_run_steps_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: agent_run_steps_id_seq; Type: SEQUENCE OWNED BY; Schema: legacy; Owner: -
--

ALTER SEQUENCE legacy.agent_run_steps_id_seq OWNED BY legacy.agent_run_steps.id;


--
-- Name: agent_runs; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.agent_runs (
    id text NOT NULL,
    workspace_id text NOT NULL,
    agent_id text NOT NULL,
    work_item_id text NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    instructions text DEFAULT ''::text NOT NULL,
    summary text DEFAULT ''::text NOT NULL,
    pull_request_url text DEFAULT ''::text NOT NULL,
    log text DEFAULT ''::text NOT NULL,
    requested_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    question text DEFAULT ''::text NOT NULL,
    source text DEFAULT 'manual'::text NOT NULL,
    CONSTRAINT agent_runs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'needs_input'::text, 'succeeded'::text, 'failed'::text, 'cancelled'::text])))
);


--
-- Name: agents; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.agents (
    id text NOT NULL,
    workspace_id text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    token_hash text NOT NULL,
    last_seen_at timestamp with time zone,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    user_id text,
    oauth_client_id text,
    description text DEFAULT ''::text NOT NULL,
    CONSTRAINT agents_kind_check CHECK ((kind = ANY (ARRAY['claude_code'::text, 'codex'::text, 'custom'::text, 'mcp'::text])))
);


--
-- Name: ai_credit_ledger; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_credit_ledger (
    id bigint NOT NULL,
    workspace_id text NOT NULL,
    amount bigint NOT NULL,
    kind text NOT NULL,
    reference text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT ai_credit_ledger_kind_check CHECK ((kind = ANY (ARRAY['topup'::text, 'usage'::text])))
);


--
-- Name: ai_credit_ledger_id_seq; Type: SEQUENCE; Schema: legacy; Owner: -
--

CREATE SEQUENCE legacy.ai_credit_ledger_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ai_credit_ledger_id_seq; Type: SEQUENCE OWNED BY; Schema: legacy; Owner: -
--

ALTER SEQUENCE legacy.ai_credit_ledger_id_seq OWNED BY legacy.ai_credit_ledger.id;


--
-- Name: ai_digest_settings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_digest_settings (
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    frequency text DEFAULT 'off'::text NOT NULL,
    timezone text DEFAULT ''::text NOT NULL,
    last_sent_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT ai_digest_settings_frequency_check CHECK ((frequency = ANY (ARRAY['off'::text, 'daily'::text, 'weekly'::text])))
);


--
-- Name: ai_digests; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_digests (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    frequency text NOT NULL,
    body text NOT NULL,
    period_start timestamp with time zone NOT NULL,
    period_end timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: ai_guidance; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_guidance (
    workspace_id text NOT NULL,
    scope text NOT NULL,
    subject text DEFAULT ''::text NOT NULL,
    body text NOT NULL,
    updated_by text,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT ai_guidance_scope_check CHECK ((scope = ANY (ARRAY['workspace'::text, 'project'::text, 'user'::text])))
);


--
-- Name: ai_mentions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_mentions (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    entity_kind text NOT NULL,
    entity_id text NOT NULL,
    comment_id text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    reply_id text DEFAULT ''::text NOT NULL,
    last_error text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    finished_at timestamp with time zone,
    CONSTRAINT ai_mentions_entity_kind_check CHECK ((entity_kind = ANY (ARRAY['work_item'::text, 'page'::text]))),
    CONSTRAINT ai_mentions_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'running'::text, 'done'::text, 'failed'::text, 'limited'::text])))
);


--
-- Name: ai_settings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_settings (
    workspace_id text NOT NULL,
    provider text NOT NULL,
    base_url text DEFAULT ''::text NOT NULL,
    model text NOT NULL,
    api_key_cipher bytea,
    key_hint text DEFAULT ''::text NOT NULL,
    updated_by text,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    embedding_model text DEFAULT ''::text NOT NULL,
    CONSTRAINT ai_settings_provider_check CHECK ((provider = ANY (ARRAY['anthropic'::text, 'openai_compatible'::text, 'credits'::text])))
);


--
-- Name: ai_skills; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_skills (
    id text NOT NULL,
    workspace_id text NOT NULL,
    owner_id text,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    prompt text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: ai_spend_limits; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_spend_limits (
    workspace_id text NOT NULL,
    scope text NOT NULL,
    subject text DEFAULT ''::text NOT NULL,
    monthly_limit bigint NOT NULL,
    updated_by text,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT ai_spend_limits_monthly_limit_check CHECK ((monthly_limit >= 0)),
    CONSTRAINT ai_spend_limits_scope_check CHECK ((scope = ANY (ARRAY['workspace'::text, 'user'::text, 'source'::text])))
);


--
-- Name: ai_suggestions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_suggestions (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    work_item_id text NOT NULL,
    kind text NOT NULL,
    value text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    decided_by text,
    decided_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT ai_suggestions_kind_check CHECK ((kind = ANY (ARRAY['assignee'::text, 'label'::text, 'module'::text, 'duplicate'::text, 'related'::text]))),
    CONSTRAINT ai_suggestions_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'accepted'::text, 'dismissed'::text, 'applied'::text])))
);


--
-- Name: ai_topups; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_topups (
    id text NOT NULL,
    workspace_id text NOT NULL,
    amount bigint NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    paid_at timestamp with time zone,
    CONSTRAINT ai_topups_amount_check CHECK ((amount > 0)),
    CONSTRAINT ai_topups_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'paid'::text, 'failed'::text])))
);


--
-- Name: ai_triage_runs; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_triage_runs (
    work_item_id text NOT NULL,
    workspace_id text NOT NULL,
    status text DEFAULT 'running'::text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    last_error text DEFAULT ''::text NOT NULL,
    next_attempt_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT ai_triage_runs_status_check CHECK ((status = ANY (ARRAY['running'::text, 'done'::text, 'failed'::text])))
);


--
-- Name: ai_triage_settings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_triage_settings (
    project_id text NOT NULL,
    workspace_id text NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    assignee text DEFAULT 'show'::text NOT NULL,
    labels text DEFAULT 'show'::text NOT NULL,
    module text DEFAULT 'show'::text NOT NULL,
    duplicates text DEFAULT 'show'::text NOT NULL,
    related text DEFAULT 'show'::text NOT NULL,
    enabled_at timestamp with time zone,
    updated_by text,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT ai_triage_settings_assignee_check CHECK ((assignee = ANY (ARRAY['off'::text, 'show'::text, 'auto'::text]))),
    CONSTRAINT ai_triage_settings_duplicates_check CHECK ((duplicates = ANY (ARRAY['off'::text, 'show'::text, 'auto'::text]))),
    CONSTRAINT ai_triage_settings_labels_check CHECK ((labels = ANY (ARRAY['off'::text, 'show'::text, 'auto'::text]))),
    CONSTRAINT ai_triage_settings_module_check CHECK ((module = ANY (ARRAY['off'::text, 'show'::text, 'auto'::text]))),
    CONSTRAINT ai_triage_settings_related_check CHECK ((related = ANY (ARRAY['off'::text, 'show'::text, 'auto'::text])))
);


--
-- Name: ai_usage; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.ai_usage (
    id bigint NOT NULL,
    workspace_id text NOT NULL,
    user_id text,
    feature text NOT NULL,
    model text NOT NULL,
    input_tokens bigint DEFAULT 0 NOT NULL,
    output_tokens bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    cost bigint DEFAULT 0 NOT NULL,
    billed boolean DEFAULT false NOT NULL
);


--
-- Name: ai_usage_id_seq; Type: SEQUENCE; Schema: legacy; Owner: -
--

CREATE SEQUENCE legacy.ai_usage_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: ai_usage_id_seq; Type: SEQUENCE OWNED BY; Schema: legacy; Owner: -
--

ALTER SEQUENCE legacy.ai_usage_id_seq OWNED BY legacy.ai_usage.id;


--
-- Name: api_tokens; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.api_tokens (
    id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text NOT NULL,
    name text NOT NULL,
    token_hash text NOT NULL,
    prefix text NOT NULL,
    scopes text NOT NULL,
    last_used_at timestamp with time zone,
    expires_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    project_ids text DEFAULT ''::text NOT NULL,
    CONSTRAINT api_tokens_scopes_check CHECK ((scopes = ANY (ARRAY['read'::text, 'read,write'::text, 'read,write,admin'::text])))
);


--
-- Name: attachments; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.attachments (
    id text NOT NULL,
    workspace_id text NOT NULL,
    work_item_id text NOT NULL,
    name text NOT NULL,
    content_type text DEFAULT ''::text NOT NULL,
    size bigint DEFAULT 0 NOT NULL,
    storage_key text NOT NULL,
    uploaded_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: automations; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.automations (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    trigger text NOT NULL,
    conditions jsonb DEFAULT '{}'::jsonb NOT NULL,
    actions jsonb DEFAULT '[]'::jsonb NOT NULL,
    active boolean DEFAULT true NOT NULL,
    run_count integer DEFAULT 0 NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT automations_trigger_check CHECK ((trigger = ANY (ARRAY['created'::text, 'state_changed'::text, 'commented'::text, 'entered_intake'::text, 'sla_at_risk'::text, 'sla_breached'::text])))
);


--
-- Name: calendar_feeds; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.calendar_feeds (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    token_hash text NOT NULL,
    include_due_dates boolean DEFAULT false NOT NULL,
    last_used_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: channels; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.channels (
    id text NOT NULL,
    workspace_id text NOT NULL,
    kind text NOT NULL,
    name text NOT NULL,
    project_id text DEFAULT ''::text NOT NULL,
    target text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    last_error text DEFAULT ''::text NOT NULL,
    CONSTRAINT channels_kind_check CHECK ((kind = ANY (ARRAY['slack'::text, 'telegram'::text])))
);


--
-- Name: comments; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.comments (
    id text NOT NULL,
    workspace_id text NOT NULL,
    work_item_id text NOT NULL,
    author_id text,
    body text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    bot text DEFAULT ''::text NOT NULL,
    requester_reply boolean DEFAULT false NOT NULL,
    external_author text DEFAULT ''::text NOT NULL
);


--
-- Name: contributions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.contributions (
    id text NOT NULL,
    workspace_id text NOT NULL,
    amount bigint NOT NULL,
    months integer DEFAULT 1 NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    provider text DEFAULT ''::text NOT NULL,
    provider_ref text DEFAULT ''::text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    paid_at timestamp with time zone,
    CONSTRAINT contributions_amount_check CHECK ((amount > 0)),
    CONSTRAINT contributions_months_check CHECK (((months >= 1) AND (months <= 24))),
    CONSTRAINT contributions_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'paid'::text, 'failed'::text])))
);


--
-- Name: customer_requests; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.customer_requests (
    customer_id text NOT NULL,
    work_item_id text,
    id text DEFAULT md5(((random())::text || (clock_timestamp())::text)) NOT NULL,
    workspace_id text,
    module_id text,
    body text DEFAULT ''::text NOT NULL,
    source text DEFAULT 'manual'::text NOT NULL,
    important boolean DEFAULT false NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT customer_requests_source_check CHECK ((source = ANY (ARRAY['manual'::text, 'form'::text, 'email'::text, 'slack'::text, 'api'::text, 'import'::text]))),
    CONSTRAINT customer_requests_target CHECK (((work_item_id IS NOT NULL) OR (module_id IS NOT NULL)))
);


--
-- Name: customers; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.customers (
    id text NOT NULL,
    workspace_id text NOT NULL,
    name text NOT NULL,
    email text DEFAULT ''::text NOT NULL,
    website text DEFAULT ''::text NOT NULL,
    notes text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    domain text DEFAULT ''::text NOT NULL
);


--
-- Name: cycle_schedules; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.cycle_schedules (
    project_id text NOT NULL,
    workspace_id text NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    length_weeks integer DEFAULT 2 NOT NULL,
    start_weekday integer DEFAULT 1 NOT NULL,
    timezone text DEFAULT 'UTC'::text NOT NULL,
    cooldown_weeks integer DEFAULT 0 NOT NULL,
    upcoming_count integer DEFAULT 2 NOT NULL,
    auto_add_started boolean DEFAULT false NOT NULL,
    auto_add_completed boolean DEFAULT false NOT NULL,
    anchor_date date,
    anchor_index integer DEFAULT 1 NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT cycle_schedules_cooldown_weeks_check CHECK (((cooldown_weeks >= 0) AND (cooldown_weeks <= 2))),
    CONSTRAINT cycle_schedules_length_weeks_check CHECK (((length_weeks >= 1) AND (length_weeks <= 8))),
    CONSTRAINT cycle_schedules_start_weekday_check CHECK (((start_weekday >= 0) AND (start_weekday <= 6))),
    CONSTRAINT cycle_schedules_upcoming_count_check CHECK (((upcoming_count >= 1) AND (upcoming_count <= 15)))
);


--
-- Name: cycles; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.cycles (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    start_date date,
    end_date date,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    auto_index integer,
    closed_at timestamp with time zone
);


--
-- Name: dashboard_widgets; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.dashboard_widgets (
    id text NOT NULL,
    dashboard_id text NOT NULL,
    kind text NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    width text DEFAULT 'half'::text NOT NULL,
    "position" double precision DEFAULT 0 NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT dashboard_widgets_kind_check CHECK ((kind = ANY (ARRAY['chart'::text, 'metric'::text, 'table'::text]))),
    CONSTRAINT dashboard_widgets_width_check CHECK ((width = ANY (ARRAY['third'::text, 'half'::text, 'two_thirds'::text, 'full'::text])))
);


--
-- Name: dashboards; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.dashboards (
    id text NOT NULL,
    workspace_id text NOT NULL,
    owner_id text,
    scope text DEFAULT 'personal'::text NOT NULL,
    project_id text,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    filters jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT dashboards_check CHECK (((scope = 'project'::text) = (project_id IS NOT NULL))),
    CONSTRAINT dashboards_scope_check CHECK ((scope = ANY (ARRAY['personal'::text, 'project'::text, 'workspace'::text])))
);


--
-- Name: documents; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.documents (
    name text NOT NULL,
    workspace_id text NOT NULL,
    state bytea,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: embedding_queue; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.embedding_queue (
    workspace_id text NOT NULL,
    entity_kind text NOT NULL,
    entity_id text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    last_error text DEFAULT ''::text NOT NULL,
    queued_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    next_attempt_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT embedding_queue_entity_kind_check CHECK ((entity_kind = ANY (ARRAY['work_item'::text, 'page'::text])))
);


--
-- Name: embeddings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.embeddings (
    workspace_id text NOT NULL,
    entity_kind text NOT NULL,
    entity_id text NOT NULL,
    model text NOT NULL,
    dims integer NOT NULL,
    vector bytea NOT NULL,
    content_hash text NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT embeddings_dims_check CHECK ((dims > 0)),
    CONSTRAINT embeddings_entity_kind_check CHECK ((entity_kind = ANY (ARRAY['work_item'::text, 'page'::text])))
);


--
-- Name: events_outbox; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.events_outbox (
    id bigint NOT NULL,
    workspace_id text NOT NULL,
    project_id text DEFAULT ''::text NOT NULL,
    event_type text NOT NULL,
    entity_id text NOT NULL,
    actor_id text DEFAULT ''::text NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    processed_at timestamp with time zone
);


--
-- Name: events_outbox_id_seq; Type: SEQUENCE; Schema: legacy; Owner: -
--

CREATE SEQUENCE legacy.events_outbox_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: events_outbox_id_seq; Type: SEQUENCE OWNED BY; Schema: legacy; Owner: -
--

ALTER SEQUENCE legacy.events_outbox_id_seq OWNED BY legacy.events_outbox.id;


--
-- Name: favorites; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.favorites (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    kind text NOT NULL,
    entity_id text NOT NULL,
    "position" double precision DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT favorites_kind_check CHECK ((kind = ANY (ARRAY['view'::text, 'project'::text, 'module'::text, 'cycle'::text, 'page'::text, 'wiki_page'::text, 'initiative'::text])))
);


--
-- Name: files; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.files (
    id text NOT NULL,
    user_id text NOT NULL,
    owner_type text NOT NULL,
    owner_id text NOT NULL,
    type text NOT NULL,
    filename text NOT NULL,
    original_name text,
    mime_type text,
    size integer,
    storage_path text NOT NULL,
    public boolean DEFAULT true,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);


--
-- Name: funding_periods; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.funding_periods (
    month date NOT NULL,
    cost_infra bigint DEFAULT 0 NOT NULL,
    cost_people bigint DEFAULT 0 NOT NULL,
    cost_support bigint DEFAULT 0 NOT NULL,
    carry_in bigint DEFAULT 0 NOT NULL,
    missed_streak integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: github_app_installations; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_app_installations (
    installation_id bigint NOT NULL,
    workspace_id text NOT NULL,
    account_login text DEFAULT ''::text NOT NULL,
    account_type text DEFAULT ''::text NOT NULL,
    repository_selection text DEFAULT ''::text NOT NULL,
    suspended_at timestamp with time zone,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    last_event_at timestamp with time zone
);


--
-- Name: github_comment_links; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_comment_links (
    comment_id text NOT NULL,
    workspace_id text NOT NULL,
    github_comment_id bigint NOT NULL,
    origin text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT github_comment_links_origin_check CHECK ((origin = ANY (ARRAY['github'::text, 'alur'::text])))
);


--
-- Name: github_installation_repositories; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_installation_repositories (
    installation_id bigint NOT NULL,
    repository text NOT NULL,
    private boolean DEFAULT false NOT NULL
);


--
-- Name: github_issue_links; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_issue_links (
    work_item_id text NOT NULL,
    workspace_id text NOT NULL,
    repository text NOT NULL,
    issue_number integer NOT NULL,
    issue_url text DEFAULT ''::text NOT NULL,
    origin text NOT NULL,
    synced_title text DEFAULT ''::text NOT NULL,
    synced_body text DEFAULT ''::text NOT NULL,
    synced_state text DEFAULT 'open'::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT github_issue_links_origin_check CHECK ((origin = ANY (ARRAY['github'::text, 'alur'::text])))
);


--
-- Name: github_issue_mappings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_issue_mappings (
    id text NOT NULL,
    workspace_id text NOT NULL,
    integration_id text NOT NULL,
    repository text NOT NULL,
    project_id text NOT NULL,
    last_error text DEFAULT ''::text NOT NULL,
    last_error_at timestamp with time zone,
    last_synced_at timestamp with time zone,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: github_pending_comments; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_pending_comments (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    repository text NOT NULL,
    number integer NOT NULL,
    path text NOT NULL,
    line integer NOT NULL,
    side text NOT NULL,
    start_line integer,
    body text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    start_side text DEFAULT ''::text NOT NULL,
    CONSTRAINT github_pending_comments_side_check CHECK ((side = ANY (ARRAY['LEFT'::text, 'RIGHT'::text]))),
    CONSTRAINT github_pending_comments_start_side_check CHECK ((start_side = ANY (ARRAY[''::text, 'LEFT'::text, 'RIGHT'::text])))
);


--
-- Name: github_project_settings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_project_settings (
    project_id text NOT NULL,
    workspace_id text NOT NULL,
    start_on_branch boolean DEFAULT false NOT NULL,
    start_on_pull_request boolean DEFAULT false NOT NULL,
    complete_on_merge boolean DEFAULT false NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: github_pull_requests; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_pull_requests (
    id text NOT NULL,
    workspace_id text NOT NULL,
    repository text NOT NULL,
    number integer NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    html_url text DEFAULT ''::text NOT NULL,
    author_login text DEFAULT ''::text NOT NULL,
    state text DEFAULT 'open'::text NOT NULL,
    draft boolean DEFAULT false NOT NULL,
    merged boolean DEFAULT false NOT NULL,
    head_ref text DEFAULT ''::text NOT NULL,
    base_ref text DEFAULT ''::text NOT NULL,
    requested_reviewers text[] DEFAULT '{}'::text[] NOT NULL,
    reviewers text[] DEFAULT '{}'::text[] NOT NULL,
    additions integer DEFAULT 0 NOT NULL,
    deletions integer DEFAULT 0 NOT NULL,
    changed_files integer DEFAULT 0 NOT NULL,
    checks text DEFAULT ''::text NOT NULL,
    review text DEFAULT ''::text NOT NULL,
    github_created_at timestamp with time zone,
    github_updated_at timestamp with time zone,
    synced_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: github_repositories; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_repositories (
    id text NOT NULL,
    workspace_id text NOT NULL,
    repository text NOT NULL,
    project_id text NOT NULL,
    last_synced_at timestamp with time zone,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: github_viewed_files; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.github_viewed_files (
    user_id text NOT NULL,
    workspace_id text NOT NULL,
    repository text NOT NULL,
    number integer NOT NULL,
    path text NOT NULL,
    blob_sha text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: goose_db_version; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.goose_db_version (
    id integer NOT NULL,
    version_id bigint NOT NULL,
    is_applied boolean NOT NULL,
    tstamp timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: goose_db_version_id_seq; Type: SEQUENCE; Schema: legacy; Owner: -
--

ALTER TABLE legacy.goose_db_version ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME legacy.goose_db_version_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: import_records; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.import_records (
    import_id text NOT NULL,
    entity_type text NOT NULL,
    entity_id text NOT NULL
);


--
-- Name: imports; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.imports (
    id text NOT NULL,
    workspace_id text NOT NULL,
    created_by text,
    source text NOT NULL,
    mode text NOT NULL,
    status text NOT NULL,
    dry_run boolean DEFAULT false NOT NULL,
    progress integer DEFAULT 0 NOT NULL,
    total integer DEFAULT 0 NOT NULL,
    summary jsonb DEFAULT '{}'::jsonb NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    finished_at timestamp with time zone,
    undone_at timestamp with time zone,
    options jsonb DEFAULT '{}'::jsonb NOT NULL,
    preview bytea,
    preview_sealed boolean DEFAULT false NOT NULL,
    preview_expires_at timestamp with time zone,
    owner text DEFAULT ''::text NOT NULL,
    heartbeat_at timestamp with time zone,
    CONSTRAINT imports_mode_check CHECK ((mode = ANY (ARRAY['api'::text, 'csv'::text]))),
    CONSTRAINT imports_source_check CHECK ((source = ANY (ARRAY['linear'::text, 'jira'::text])))
);


--
-- Name: initiative_modules; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.initiative_modules (
    initiative_id text NOT NULL,
    module_id text NOT NULL
);


--
-- Name: initiative_projects; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.initiative_projects (
    initiative_id text NOT NULL,
    project_id text NOT NULL
);


--
-- Name: initiative_resources; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.initiative_resources (
    id text NOT NULL,
    workspace_id text NOT NULL,
    initiative_id text NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    url text DEFAULT ''::text NOT NULL,
    page_id text,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT initiative_resources_check CHECK (((url <> ''::text) OR (page_id IS NOT NULL)))
);


--
-- Name: initiatives; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.initiatives (
    id text NOT NULL,
    workspace_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'planned'::text NOT NULL,
    start_date date,
    target_date date,
    lead_id text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT initiatives_status_check CHECK ((status = ANY (ARRAY['planned'::text, 'active'::text, 'completed'::text, 'cancelled'::text])))
);


--
-- Name: intake_email_settings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.intake_email_settings (
    workspace_id text NOT NULL,
    secret_hash text DEFAULT ''::text NOT NULL,
    exclude_domains jsonb DEFAULT '[]'::jsonb NOT NULL,
    hourly_limit integer DEFAULT 10 NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    basic_user text DEFAULT ''::text NOT NULL,
    basic_password_hash text DEFAULT ''::text NOT NULL,
    CONSTRAINT intake_email_settings_hourly_limit_check CHECK (((hourly_limit >= 1) AND (hourly_limit <= 1000)))
);


--
-- Name: intake_messages; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.intake_messages (
    id text NOT NULL,
    workspace_id text NOT NULL,
    thread_id text,
    direction text NOT NULL,
    external_id text DEFAULT ''::text NOT NULL,
    sender text DEFAULT ''::text NOT NULL,
    comment_id text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT intake_messages_direction_check CHECK ((direction = ANY (ARRAY['in'::text, 'out'::text])))
);


--
-- Name: intake_outbox; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.intake_outbox (
    id text NOT NULL,
    workspace_id text NOT NULL,
    kind text NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    ordering_key text DEFAULT ''::text NOT NULL,
    dedup_key text DEFAULT ''::text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    next_attempt_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    locked_until timestamp with time zone,
    done_at timestamp with time zone,
    failed_at timestamp with time zone,
    last_error text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: intake_threads; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.intake_threads (
    id text NOT NULL,
    workspace_id text NOT NULL,
    work_item_id text NOT NULL,
    source text NOT NULL,
    reply_token text,
    requester_email text DEFAULT ''::text NOT NULL,
    requester_name text DEFAULT ''::text NOT NULL,
    subject text DEFAULT ''::text NOT NULL,
    slack_channel text DEFAULT ''::text NOT NULL,
    slack_thread_ts text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    sender_unverified boolean DEFAULT false NOT NULL,
    CONSTRAINT intake_threads_source_check CHECK ((source = ANY (ARRAY['email'::text, 'slack'::text])))
);


--
-- Name: integrations; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.integrations (
    id text NOT NULL,
    workspace_id text NOT NULL,
    kind text NOT NULL,
    secret text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    last_event_at timestamp with time zone,
    token_cipher text DEFAULT ''::text NOT NULL,
    token_hint text DEFAULT ''::text NOT NULL,
    CONSTRAINT integrations_kind_check CHECK ((kind = 'github'::text))
);


--
-- Name: labels; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.labels (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    color text DEFAULT '#8b95a1'::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    parent_id text,
    group_mode text DEFAULT ''::text NOT NULL,
    CONSTRAINT labels_group_mode_check CHECK ((group_mode = ANY (ARRAY[''::text, 'single'::text, 'multi'::text])))
);


--
-- Name: loop_audit; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.loop_audit (
    id bigint NOT NULL,
    workspace_id text NOT NULL,
    loop_id text NOT NULL,
    loop_run_id text,
    tool text NOT NULL,
    target text DEFAULT ''::text NOT NULL,
    detail text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: loop_audit_id_seq; Type: SEQUENCE; Schema: legacy; Owner: -
--

CREATE SEQUENCE legacy.loop_audit_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: loop_audit_id_seq; Type: SEQUENCE OWNED BY; Schema: legacy; Owner: -
--

ALTER SEQUENCE legacy.loop_audit_id_seq OWNED BY legacy.loop_audit.id;


--
-- Name: loop_runs; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.loop_runs (
    id text NOT NULL,
    loop_id text NOT NULL,
    workspace_id text NOT NULL,
    version integer NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    trigger_kind text NOT NULL,
    work_item_id text,
    input jsonb DEFAULT '{}'::jsonb NOT NULL,
    tool_calls jsonb DEFAULT '[]'::jsonb NOT NULL,
    output text DEFAULT ''::text NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    model text DEFAULT ''::text NOT NULL,
    input_tokens bigint DEFAULT 0 NOT NULL,
    output_tokens bigint DEFAULT 0 NOT NULL,
    cost_micros bigint DEFAULT 0 NOT NULL,
    requested_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    CONSTRAINT loop_runs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'succeeded'::text, 'failed'::text, 'refused'::text])))
);


--
-- Name: loop_templates; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.loop_templates (
    id text NOT NULL,
    workspace_id text NOT NULL,
    name text NOT NULL,
    config jsonb NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: loop_trigger_marks; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.loop_trigger_marks (
    loop_id text NOT NULL,
    mark text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: loop_versions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.loop_versions (
    loop_id text NOT NULL,
    version integer NOT NULL,
    config jsonb NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: loops; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.loops (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text,
    name text NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    published_version integer,
    active boolean DEFAULT false NOT NULL,
    trigger_kind text DEFAULT ''::text NOT NULL,
    next_run_at timestamp with time zone,
    webhook_token text,
    webhook_secret_cipher bytea,
    run_count integer DEFAULT 0 NOT NULL,
    last_run_at timestamp with time zone,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: milestones; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.milestones (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    module_id text,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    target_date date,
    "position" double precision DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: module_members; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.module_members (
    module_id text NOT NULL,
    user_id text NOT NULL
);


--
-- Name: module_resources; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.module_resources (
    id text NOT NULL,
    workspace_id text NOT NULL,
    module_id text NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    url text DEFAULT ''::text NOT NULL,
    page_id text,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT module_resources_check CHECK (((url <> ''::text) OR (page_id IS NOT NULL)))
);


--
-- Name: modules; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.modules (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'planned'::text NOT NULL,
    lead_id text,
    start_date date,
    target_date date,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    priority text DEFAULT 'none'::text NOT NULL,
    start_precision text DEFAULT 'day'::text NOT NULL,
    target_precision text DEFAULT 'day'::text NOT NULL,
    CONSTRAINT modules_priority_check CHECK ((priority = ANY (ARRAY['none'::text, 'urgent'::text, 'high'::text, 'medium'::text, 'low'::text]))),
    CONSTRAINT modules_start_precision_check CHECK ((start_precision = ANY (ARRAY['day'::text, 'month'::text, 'quarter'::text, 'half'::text, 'year'::text]))),
    CONSTRAINT modules_status_check CHECK ((status = ANY (ARRAY['backlog'::text, 'planned'::text, 'in_progress'::text, 'paused'::text, 'completed'::text, 'cancelled'::text]))),
    CONSTRAINT modules_target_precision_check CHECK ((target_precision = ANY (ARRAY['day'::text, 'month'::text, 'quarter'::text, 'half'::text, 'year'::text])))
);


--
-- Name: notification_preferences; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.notification_preferences (
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    email text DEFAULT 'off'::text NOT NULL,
    CONSTRAINT notification_preferences_email_check CHECK ((email = ANY (ARRAY['off'::text, 'instant'::text])))
);


--
-- Name: notifications; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.notifications (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    actor_id text,
    kind text NOT NULL,
    work_item_id text,
    title text NOT NULL,
    read_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    emailed_at timestamp with time zone,
    pushed_at timestamp with time zone,
    entity_kind text DEFAULT ''::text NOT NULL,
    entity_id text DEFAULT ''::text NOT NULL,
    link text DEFAULT ''::text NOT NULL,
    snoozed_at timestamp with time zone,
    snoozed_until timestamp with time zone,
    snooze_on_activity boolean DEFAULT false NOT NULL
);


--
-- Name: oauth_clients; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.oauth_clients (
    id text NOT NULL,
    name text NOT NULL,
    redirect_uris text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: oauth_codes; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.oauth_codes (
    code_hash text NOT NULL,
    client_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text NOT NULL,
    scopes text NOT NULL,
    redirect_uri text NOT NULL,
    code_challenge text NOT NULL,
    resource text NOT NULL,
    grant_id text,
    used_at timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT oauth_codes_scopes_check CHECK ((scopes = ANY (ARRAY['read'::text, 'read,write'::text])))
);


--
-- Name: oauth_grants; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.oauth_grants (
    id text NOT NULL,
    client_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text NOT NULL,
    scopes text NOT NULL,
    resource text NOT NULL,
    last_used_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT oauth_grants_scopes_check CHECK ((scopes = ANY (ARRAY['read'::text, 'read,write'::text])))
);


--
-- Name: oauth_tokens; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.oauth_tokens (
    id text NOT NULL,
    grant_id text NOT NULL,
    access_hash text NOT NULL,
    refresh_hash text NOT NULL,
    access_expires_at timestamp with time zone NOT NULL,
    refresh_expires_at timestamp with time zone NOT NULL,
    rotated_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: out_of_office; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.out_of_office (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    starts_on date NOT NULL,
    ends_on date NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT out_of_office_check CHECK ((ends_on >= starts_on))
);


--
-- Name: page_comments; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.page_comments (
    id text NOT NULL,
    workspace_id text NOT NULL,
    page_id text NOT NULL,
    author_id text,
    bot text DEFAULT ''::text NOT NULL,
    body text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: page_versions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.page_versions (
    id text NOT NULL,
    workspace_id text NOT NULL,
    page_id text NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    content text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: pages; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.pages (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text,
    title text DEFAULT ''::text NOT NULL,
    content text DEFAULT ''::text NOT NULL,
    archived_at timestamp with time zone,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    search tsvector GENERATED ALWAYS AS ((setweight(to_tsvector('simple'::regconfig, title), 'A'::"char") || setweight(to_tsvector('simple'::regconfig, content), 'B'::"char"))) STORED,
    parent_id text,
    public_token text
);


--
-- Name: project_members; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.project_members (
    project_id text NOT NULL,
    user_id text NOT NULL,
    role text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT project_members_role_check CHECK ((role = ANY (ARRAY['admin'::text, 'member'::text, 'viewer'::text])))
);


--
-- Name: project_rules; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.project_rules (
    project_id text NOT NULL,
    workspace_id text NOT NULL,
    estimate_scale text DEFAULT 'points'::text NOT NULL,
    close_parent_since timestamp with time zone,
    close_sub_items_since timestamp with time zone,
    stale_close_months integer DEFAULT 0 NOT NULL,
    archive_after_months integer DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT project_rules_archive_after_months_check CHECK (((archive_after_months >= 0) AND (archive_after_months <= 24))),
    CONSTRAINT project_rules_estimate_scale_check CHECK ((estimate_scale = ANY (ARRAY['none'::text, 'points'::text, 'fibonacci'::text, 'tshirt'::text, 'linear'::text]))),
    CONSTRAINT project_rules_stale_close_months_check CHECK (((stale_close_months >= 0) AND (stale_close_months <= 24)))
);


--
-- Name: projects; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.projects (
    id text NOT NULL,
    workspace_id text NOT NULL,
    name text NOT NULL,
    identifier text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    icon text DEFAULT ''::text NOT NULL,
    visibility text DEFAULT 'public'::text NOT NULL,
    lead_id text,
    next_sequence integer DEFAULT 1 NOT NULL,
    archived_at timestamp with time zone,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    intake_token text,
    member_template_id text,
    public_template_id text,
    email_token text,
    CONSTRAINT projects_visibility_check CHECK ((visibility = ANY (ARRAY['public'::text, 'private'::text])))
);


--
-- Name: properties; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.properties (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    options jsonb DEFAULT '[]'::jsonb NOT NULL,
    "position" double precision DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT properties_kind_check CHECK ((kind = ANY (ARRAY['text'::text, 'number'::text, 'date'::text, 'checkbox'::text, 'select'::text])))
);


--
-- Name: push_subscriptions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.push_subscriptions (
    id text NOT NULL,
    user_id text NOT NULL,
    endpoint text NOT NULL,
    p256dh text NOT NULL,
    auth text NOT NULL,
    user_agent text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    last_error text DEFAULT ''::text NOT NULL
);


--
-- Name: recurrences; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.recurrences (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    body jsonb NOT NULL,
    every text NOT NULL,
    next_run date NOT NULL,
    active boolean DEFAULT true NOT NULL,
    last_error text DEFAULT ''::text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT recurrences_every_check CHECK ((every = ANY (ARRAY['day'::text, 'week'::text, 'month'::text])))
);


--
-- Name: releases; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.releases (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'planned'::text NOT NULL,
    release_date date,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT releases_status_check CHECK ((status = ANY (ARRAY['planned'::text, 'released'::text])))
);


--
-- Name: reminders; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.reminders (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    kind text NOT NULL,
    entity_id text NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    remind_at timestamp with time zone NOT NULL,
    sent_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT reminders_kind_check CHECK ((kind = ANY (ARRAY['work_item'::text, 'page'::text, 'module'::text, 'initiative'::text])))
);


--
-- Name: saml_assertions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.saml_assertions (
    workspace_id text NOT NULL,
    assertion_id text NOT NULL,
    expires_at timestamp with time zone NOT NULL
);


--
-- Name: sessions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.sessions (
    id text NOT NULL,
    user_id text NOT NULL,
    impersonator_user_id text,
    token_hash text NOT NULL,
    user_agent text DEFAULT ''::text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    last_seen_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: sla_policies; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.sla_policies (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    "position" double precision DEFAULT 0 NOT NULL,
    conditions jsonb DEFAULT '{}'::jsonb NOT NULL,
    target text NOT NULL,
    minutes integer NOT NULL,
    active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT sla_policies_minutes_check CHECK ((minutes > 0)),
    CONSTRAINT sla_policies_target_check CHECK ((target = ANY (ARRAY['resolved'::text, 'first_response'::text])))
);


--
-- Name: sla_settings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.sla_settings (
    project_id text NOT NULL,
    workspace_id text NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    timezone text DEFAULT 'UTC'::text NOT NULL,
    business_hours jsonb DEFAULT '[]'::jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: slack_installs; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.slack_installs (
    workspace_id text NOT NULL,
    team_id text NOT NULL,
    team_name text DEFAULT ''::text NOT NULL,
    bot_user_id text DEFAULT ''::text NOT NULL,
    bot_token_sealed text NOT NULL,
    project_id text,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    installed_via text DEFAULT 'token'::text NOT NULL
);


--
-- Name: sso_connections; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.sso_connections (
    workspace_id text NOT NULL,
    issuer text NOT NULL,
    client_id text NOT NULL,
    client_secret_cipher bytea NOT NULL,
    allowed_domain text DEFAULT ''::text NOT NULL,
    updated_by text,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    protocol text DEFAULT 'oidc'::text NOT NULL,
    saml_metadata_url text DEFAULT ''::text NOT NULL,
    saml_metadata_xml text DEFAULT ''::text NOT NULL,
    saml_idp_entity_id text DEFAULT ''::text NOT NULL,
    saml_email_attribute text DEFAULT ''::text NOT NULL,
    saml_metadata_fetched_at timestamp with time zone,
    saml_metadata_error text DEFAULT ''::text NOT NULL,
    CONSTRAINT sso_connections_protocol_check CHECK ((protocol = ANY (ARRAY['oidc'::text, 'saml'::text])))
);


--
-- Name: state_transitions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.state_transitions (
    project_id text NOT NULL,
    from_state_id text NOT NULL,
    to_state_id text NOT NULL
);


--
-- Name: states; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.states (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    color text DEFAULT '#8b95a1'::text NOT NULL,
    state_group text NOT NULL,
    "position" double precision DEFAULT 0 NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT states_state_group_check CHECK ((state_group = ANY (ARRAY['backlog'::text, 'unstarted'::text, 'started'::text, 'completed'::text, 'cancelled'::text])))
);


--
-- Name: subscriptions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.subscriptions (
    id text NOT NULL,
    workspace_id text NOT NULL,
    plan_id text DEFAULT 'free'::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    provider_customer_id text,
    provider_subscription_id text,
    provider_subscription_created_at timestamp with time zone,
    provider_state_updated_at timestamp with time zone,
    provider_payment_updated_at timestamp with time zone,
    checkout_attempt_id text,
    checkout_provider text DEFAULT ''::text NOT NULL,
    checkout_plan_id text DEFAULT ''::text NOT NULL,
    checkout_interval text DEFAULT ''::text NOT NULL,
    checkout_url text,
    checkout_expires_at timestamp with time zone,
    checkout_pending_until timestamp with time zone,
    current_period_end timestamp with time zone,
    amount integer,
    currency text DEFAULT ''::text NOT NULL,
    "interval" text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    provider text DEFAULT ''::text NOT NULL
);


--
-- Name: teamspace_members; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.teamspace_members (
    teamspace_id text NOT NULL,
    user_id text NOT NULL
);


--
-- Name: teamspace_projects; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.teamspace_projects (
    teamspace_id text NOT NULL,
    project_id text NOT NULL
);


--
-- Name: teamspaces; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.teamspaces (
    id text NOT NULL,
    workspace_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    lead_id text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: templates; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.templates (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    body jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    kind text DEFAULT 'item'::text NOT NULL,
    form jsonb DEFAULT '{}'::jsonb NOT NULL,
    public boolean DEFAULT false NOT NULL,
    email_token text,
    CONSTRAINT templates_kind_check CHECK ((kind = ANY (ARRAY['item'::text, 'form'::text])))
);


--
-- Name: tokens; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.tokens (
    id text NOT NULL,
    user_id text NOT NULL,
    type text NOT NULL,
    token_hash text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);


--
-- Name: triage_rotation_members; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.triage_rotation_members (
    project_id text NOT NULL,
    user_id text NOT NULL,
    "position" integer NOT NULL
);


--
-- Name: triage_settings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.triage_settings (
    project_id text NOT NULL,
    workspace_id text NOT NULL,
    require_priority boolean DEFAULT false NOT NULL,
    rotation_auto_assign boolean DEFAULT false NOT NULL,
    rotation_period text DEFAULT 'weekly'::text NOT NULL,
    rotation_start date,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT triage_settings_rotation_period_check CHECK ((rotation_period = ANY (ARRAY['daily'::text, 'weekly'::text])))
);


--
-- Name: update_comments; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.update_comments (
    id text NOT NULL,
    update_id text NOT NULL,
    author_id text,
    body text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: update_reactions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.update_reactions (
    update_id text NOT NULL,
    user_id text NOT NULL,
    emoji text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: update_reminders; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.update_reminders (
    subject_id text NOT NULL,
    user_id text NOT NULL,
    due_on date NOT NULL,
    stage integer NOT NULL,
    sent_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: update_schedules; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.update_schedules (
    id text NOT NULL,
    workspace_id text NOT NULL,
    module_id text,
    cadence text DEFAULT 'off'::text NOT NULL,
    weekday integer DEFAULT 5 NOT NULL,
    interval_weeks integer DEFAULT 1 NOT NULL,
    anchor date DEFAULT CURRENT_DATE NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT update_schedules_cadence_check CHECK ((cadence = ANY (ARRAY['off'::text, 'weekly'::text]))),
    CONSTRAINT update_schedules_interval_weeks_check CHECK (((interval_weeks >= 1) AND (interval_weeks <= 8))),
    CONSTRAINT update_schedules_weekday_check CHECK (((weekday >= 1) AND (weekday <= 7)))
);


--
-- Name: update_subscriptions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.update_subscriptions (
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    module_id text,
    initiative_id text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT update_subscriptions_check CHECK (((module_id IS NULL) <> (initiative_id IS NULL)))
);


--
-- Name: updates; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.updates (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text DEFAULT ''::text NOT NULL,
    module_id text,
    initiative_id text,
    author_id text,
    health text NOT NULL,
    body text DEFAULT ''::text NOT NULL,
    progress double precision DEFAULT 0 NOT NULL,
    previous_progress double precision,
    started double precision DEFAULT 0 NOT NULL,
    total_count integer DEFAULT 0 NOT NULL,
    completed_count integer DEFAULT 0 NOT NULL,
    show_progress boolean DEFAULT false NOT NULL,
    edited_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT updates_check CHECK (((module_id IS NULL) <> (initiative_id IS NULL))),
    CONSTRAINT updates_health_check CHECK ((health = ANY (ARRAY['on_track'::text, 'at_risk'::text, 'off_track'::text])))
);


--
-- Name: user_github_accounts; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.user_github_accounts (
    user_id text NOT NULL,
    github_user_id bigint NOT NULL,
    login text NOT NULL,
    token_cipher text DEFAULT ''::text NOT NULL,
    refresh_cipher text DEFAULT ''::text NOT NULL,
    token_expires_at timestamp with time zone,
    branch_prefix boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: users; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.users (
    id text NOT NULL,
    email text NOT NULL,
    password_hash text,
    pending_email text,
    email_verified_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    name text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone,
    sso_workspace_id text
);


--
-- Name: view_matches; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.view_matches (
    view_id text NOT NULL,
    user_id text NOT NULL,
    work_item_id text NOT NULL,
    inside boolean DEFAULT false NOT NULL,
    closed boolean DEFAULT false NOT NULL
);


--
-- Name: view_subscriptions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.view_subscriptions (
    view_id text NOT NULL,
    user_id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    channel_id text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: views; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.views (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    layout text DEFAULT 'list'::text NOT NULL,
    filters jsonb DEFAULT '{}'::jsonb NOT NULL,
    display jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT views_layout_check CHECK ((layout = ANY (ARRAY['list'::text, 'board'::text, 'calendar'::text, 'spreadsheet'::text, 'timeline'::text])))
);


--
-- Name: webhook_deliveries; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.webhook_deliveries (
    id bigint NOT NULL,
    webhook_id text NOT NULL,
    event_type text NOT NULL,
    status integer DEFAULT 0 NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    event_id bigint,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    attempts integer DEFAULT 1 NOT NULL,
    state text DEFAULT 'failed'::text NOT NULL,
    next_attempt_at timestamp with time zone,
    duration_ms integer DEFAULT 0 NOT NULL,
    redelivery_of bigint,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    durably_queued boolean DEFAULT false NOT NULL,
    lease_token text DEFAULT ''::text NOT NULL,
    lease_expires_at timestamp with time zone
);


--
-- Name: webhook_deliveries_id_seq; Type: SEQUENCE; Schema: legacy; Owner: -
--

CREATE SEQUENCE legacy.webhook_deliveries_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: webhook_deliveries_id_seq; Type: SEQUENCE OWNED BY; Schema: legacy; Owner: -
--

ALTER SEQUENCE legacy.webhook_deliveries_id_seq OWNED BY legacy.webhook_deliveries.id;


--
-- Name: webhooks; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.webhooks (
    id text NOT NULL,
    workspace_id text NOT NULL,
    url text NOT NULL,
    secret text NOT NULL,
    active boolean DEFAULT true NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    consecutive_failures integer DEFAULT 0 NOT NULL,
    paused_at timestamp with time zone
);


--
-- Name: work_item_aliases; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_aliases (
    project_id text NOT NULL,
    sequence integer NOT NULL,
    workspace_id text NOT NULL,
    work_item_id text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: work_item_assignees; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_assignees (
    work_item_id text NOT NULL,
    user_id text NOT NULL
);


--
-- Name: work_item_drafts; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_drafts (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    project_id text,
    title text DEFAULT ''::text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    properties jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: work_item_labels; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_labels (
    work_item_id text NOT NULL,
    label_id text NOT NULL
);


--
-- Name: work_item_links; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_links (
    id text NOT NULL,
    workspace_id text NOT NULL,
    work_item_id text NOT NULL,
    kind text NOT NULL,
    url text NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    repository text DEFAULT ''::text NOT NULL,
    number integer DEFAULT 0 NOT NULL,
    state text DEFAULT 'open'::text NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    checks text DEFAULT ''::text NOT NULL,
    review text DEFAULT ''::text NOT NULL,
    CONSTRAINT work_item_links_kind_check CHECK ((kind = 'pull_request'::text))
);


--
-- Name: work_item_modules; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_modules (
    work_item_id text NOT NULL,
    module_id text NOT NULL,
    milestone_id text
);


--
-- Name: work_item_project_milestones; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_project_milestones (
    work_item_id text NOT NULL,
    milestone_id text NOT NULL
);


--
-- Name: work_item_property_values; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_property_values (
    work_item_id text NOT NULL,
    property_id text NOT NULL,
    value text NOT NULL
);


--
-- Name: work_item_relations; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_relations (
    id text NOT NULL,
    workspace_id text NOT NULL,
    work_item_id text NOT NULL,
    related_id text NOT NULL,
    relation text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT work_item_relations_relation_check CHECK ((relation = ANY (ARRAY['blocks'::text, 'relates_to'::text, 'duplicates'::text])))
);


--
-- Name: work_item_rule_marks; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_rule_marks (
    work_item_id text NOT NULL,
    rule text NOT NULL,
    mark_at timestamp with time zone NOT NULL
);


--
-- Name: work_item_state_history; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_state_history (
    id bigint NOT NULL,
    work_item_id text NOT NULL,
    state_id text NOT NULL,
    state_group text NOT NULL,
    entered_at timestamp with time zone NOT NULL
);


--
-- Name: work_item_state_history_id_seq; Type: SEQUENCE; Schema: legacy; Owner: -
--

CREATE SEQUENCE legacy.work_item_state_history_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: work_item_state_history_id_seq; Type: SEQUENCE OWNED BY; Schema: legacy; Owner: -
--

ALTER SEQUENCE legacy.work_item_state_history_id_seq OWNED BY legacy.work_item_state_history.id;


--
-- Name: work_item_subscriptions; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_subscriptions (
    work_item_id text NOT NULL,
    user_id text NOT NULL,
    subscribed boolean NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: work_item_types; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_item_types (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    name text NOT NULL,
    color text DEFAULT '#8b95a1'::text NOT NULL,
    is_epic boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: work_items; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.work_items (
    id text NOT NULL,
    workspace_id text NOT NULL,
    project_id text NOT NULL,
    sequence integer NOT NULL,
    title text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    state_id text NOT NULL,
    priority text DEFAULT 'none'::text NOT NULL,
    parent_id text,
    cycle_id text,
    estimate integer,
    start_date date,
    due_date date,
    sort_order double precision DEFAULT 0 NOT NULL,
    intake_status text DEFAULT ''::text NOT NULL,
    completed_at timestamp with time zone,
    archived_at timestamp with time zone,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    search tsvector GENERATED ALWAYS AS ((setweight(to_tsvector('simple'::regconfig, title), 'A'::"char") || setweight(to_tsvector('simple'::regconfig, description), 'B'::"char"))) STORED,
    type_id text,
    release_id text,
    intake_snoozed_until timestamp with time zone,
    intake_snoozed_at timestamp with time zone,
    intake_request_token text,
    intake_decision_comment text DEFAULT ''::text NOT NULL,
    intake_decided_at timestamp with time zone,
    from_intake boolean DEFAULT false NOT NULL,
    sla_policy_id text,
    sla_started_at timestamp with time zone,
    sla_at_risk_at timestamp with time zone,
    sla_due_at timestamp with time zone,
    sla_status text DEFAULT ''::text NOT NULL,
    sla_warned_at timestamp with time zone,
    sla_breached_at timestamp with time zone,
    delegate_id text,
    delegated_by text,
    CONSTRAINT work_items_intake_status_check CHECK ((intake_status = ANY (ARRAY[''::text, 'pending'::text, 'accepted'::text, 'declined'::text]))),
    CONSTRAINT work_items_priority_check CHECK ((priority = ANY (ARRAY['none'::text, 'urgent'::text, 'high'::text, 'medium'::text, 'low'::text]))),
    CONSTRAINT work_items_sla_status_check CHECK ((sla_status = ANY (ARRAY[''::text, 'on_track'::text, 'at_risk'::text, 'breached'::text, 'met'::text])))
);


--
-- Name: worklogs; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.worklogs (
    id text NOT NULL,
    workspace_id text NOT NULL,
    work_item_id text NOT NULL,
    user_id text,
    minutes integer NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    logged_on date NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT worklogs_minutes_check CHECK ((minutes > 0))
);


--
-- Name: workspace_audit_events; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.workspace_audit_events (
    id text NOT NULL,
    workspace_id text NOT NULL,
    actor_user_id text,
    action text NOT NULL,
    target_type text NOT NULL,
    target_id text NOT NULL,
    metadata text DEFAULT '{}'::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: workspace_funding; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.workspace_funding (
    workspace_id text NOT NULL,
    paid_until date NOT NULL
);


--
-- Name: workspace_invitations; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.workspace_invitations (
    id text NOT NULL,
    workspace_id text NOT NULL,
    email text NOT NULL,
    role text NOT NULL,
    token_hash text NOT NULL,
    invited_by text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    accepted_at timestamp with time zone,
    revoked_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT workspace_invitations_role_check CHECK ((role = ANY (ARRAY['admin'::text, 'member'::text])))
);


--
-- Name: workspace_members; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.workspace_members (
    id text NOT NULL,
    workspace_id text NOT NULL,
    user_id text NOT NULL,
    role text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT workspace_members_role_check CHECK ((role = ANY (ARRAY['owner'::text, 'admin'::text, 'member'::text])))
);


--
-- Name: workspace_tracker_settings; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.workspace_tracker_settings (
    workspace_id text NOT NULL,
    timezone text DEFAULT 'UTC'::text NOT NULL,
    updated_by text,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: workspaces; Type: TABLE; Schema: legacy; Owner: -
--

CREATE TABLE legacy.workspaces (
    id text NOT NULL,
    name text NOT NULL,
    slug text NOT NULL,
    created_by text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


--
-- Name: agent_run_steps id; Type: DEFAULT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_run_steps ALTER COLUMN id SET DEFAULT nextval('legacy.agent_run_steps_id_seq'::regclass);


--
-- Name: ai_credit_ledger id; Type: DEFAULT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_credit_ledger ALTER COLUMN id SET DEFAULT nextval('legacy.ai_credit_ledger_id_seq'::regclass);


--
-- Name: ai_usage id; Type: DEFAULT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_usage ALTER COLUMN id SET DEFAULT nextval('legacy.ai_usage_id_seq'::regclass);


--
-- Name: events_outbox id; Type: DEFAULT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.events_outbox ALTER COLUMN id SET DEFAULT nextval('legacy.events_outbox_id_seq'::regclass);


--
-- Name: loop_audit id; Type: DEFAULT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_audit ALTER COLUMN id SET DEFAULT nextval('legacy.loop_audit_id_seq'::regclass);


--
-- Name: webhook_deliveries id; Type: DEFAULT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.webhook_deliveries ALTER COLUMN id SET DEFAULT nextval('legacy.webhook_deliveries_id_seq'::regclass);


--
-- Name: work_item_state_history id; Type: DEFAULT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_state_history ALTER COLUMN id SET DEFAULT nextval('legacy.work_item_state_history_id_seq'::regclass);


--
-- Name: activities activities_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.activities
    ADD CONSTRAINT activities_pkey PRIMARY KEY (id);


--
-- Name: admin_audit_events admin_audit_events_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.admin_audit_events
    ADD CONSTRAINT admin_audit_events_pkey PRIMARY KEY (id);


--
-- Name: agent_run_messages agent_run_messages_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_run_messages
    ADD CONSTRAINT agent_run_messages_pkey PRIMARY KEY (id);


--
-- Name: agent_run_steps agent_run_steps_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_run_steps
    ADD CONSTRAINT agent_run_steps_pkey PRIMARY KEY (id);


--
-- Name: agent_runs agent_runs_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_runs
    ADD CONSTRAINT agent_runs_pkey PRIMARY KEY (id);


--
-- Name: agents agents_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agents
    ADD CONSTRAINT agents_pkey PRIMARY KEY (id);


--
-- Name: agents agents_token_hash_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agents
    ADD CONSTRAINT agents_token_hash_key UNIQUE (token_hash);


--
-- Name: ai_credit_ledger ai_credit_ledger_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_credit_ledger
    ADD CONSTRAINT ai_credit_ledger_pkey PRIMARY KEY (id);


--
-- Name: ai_digest_settings ai_digest_settings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_digest_settings
    ADD CONSTRAINT ai_digest_settings_pkey PRIMARY KEY (workspace_id, user_id);


--
-- Name: ai_digests ai_digests_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_digests
    ADD CONSTRAINT ai_digests_pkey PRIMARY KEY (id);


--
-- Name: ai_guidance ai_guidance_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_guidance
    ADD CONSTRAINT ai_guidance_pkey PRIMARY KEY (workspace_id, scope, subject);


--
-- Name: ai_mentions ai_mentions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_mentions
    ADD CONSTRAINT ai_mentions_pkey PRIMARY KEY (id);


--
-- Name: ai_settings ai_settings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_settings
    ADD CONSTRAINT ai_settings_pkey PRIMARY KEY (workspace_id);


--
-- Name: ai_skills ai_skills_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_skills
    ADD CONSTRAINT ai_skills_pkey PRIMARY KEY (id);


--
-- Name: ai_spend_limits ai_spend_limits_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_spend_limits
    ADD CONSTRAINT ai_spend_limits_pkey PRIMARY KEY (workspace_id, scope, subject);


--
-- Name: ai_suggestions ai_suggestions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_suggestions
    ADD CONSTRAINT ai_suggestions_pkey PRIMARY KEY (id);


--
-- Name: ai_suggestions ai_suggestions_work_item_id_kind_value_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_suggestions
    ADD CONSTRAINT ai_suggestions_work_item_id_kind_value_key UNIQUE (work_item_id, kind, value);


--
-- Name: ai_topups ai_topups_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_topups
    ADD CONSTRAINT ai_topups_pkey PRIMARY KEY (id);


--
-- Name: ai_triage_runs ai_triage_runs_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_triage_runs
    ADD CONSTRAINT ai_triage_runs_pkey PRIMARY KEY (work_item_id);


--
-- Name: ai_triage_settings ai_triage_settings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_triage_settings
    ADD CONSTRAINT ai_triage_settings_pkey PRIMARY KEY (project_id);


--
-- Name: ai_usage ai_usage_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_usage
    ADD CONSTRAINT ai_usage_pkey PRIMARY KEY (id);


--
-- Name: api_tokens api_tokens_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.api_tokens
    ADD CONSTRAINT api_tokens_pkey PRIMARY KEY (id);


--
-- Name: api_tokens api_tokens_token_hash_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.api_tokens
    ADD CONSTRAINT api_tokens_token_hash_key UNIQUE (token_hash);


--
-- Name: attachments attachments_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.attachments
    ADD CONSTRAINT attachments_pkey PRIMARY KEY (id);


--
-- Name: automations automations_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.automations
    ADD CONSTRAINT automations_pkey PRIMARY KEY (id);


--
-- Name: calendar_feeds calendar_feeds_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.calendar_feeds
    ADD CONSTRAINT calendar_feeds_pkey PRIMARY KEY (id);


--
-- Name: calendar_feeds calendar_feeds_token_hash_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.calendar_feeds
    ADD CONSTRAINT calendar_feeds_token_hash_key UNIQUE (token_hash);


--
-- Name: calendar_feeds calendar_feeds_workspace_id_user_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.calendar_feeds
    ADD CONSTRAINT calendar_feeds_workspace_id_user_id_key UNIQUE (workspace_id, user_id);


--
-- Name: channels channels_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.channels
    ADD CONSTRAINT channels_pkey PRIMARY KEY (id);


--
-- Name: comments comments_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.comments
    ADD CONSTRAINT comments_pkey PRIMARY KEY (id);


--
-- Name: contributions contributions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.contributions
    ADD CONSTRAINT contributions_pkey PRIMARY KEY (id);


--
-- Name: customer_requests customer_requests_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.customer_requests
    ADD CONSTRAINT customer_requests_pkey PRIMARY KEY (id);


--
-- Name: customers customers_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.customers
    ADD CONSTRAINT customers_pkey PRIMARY KEY (id);


--
-- Name: customers customers_workspace_id_name_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.customers
    ADD CONSTRAINT customers_workspace_id_name_key UNIQUE (workspace_id, name);


--
-- Name: cycle_schedules cycle_schedules_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.cycle_schedules
    ADD CONSTRAINT cycle_schedules_pkey PRIMARY KEY (project_id);


--
-- Name: cycles cycles_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.cycles
    ADD CONSTRAINT cycles_pkey PRIMARY KEY (id);


--
-- Name: dashboard_widgets dashboard_widgets_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.dashboard_widgets
    ADD CONSTRAINT dashboard_widgets_pkey PRIMARY KEY (id);


--
-- Name: dashboards dashboards_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.dashboards
    ADD CONSTRAINT dashboards_pkey PRIMARY KEY (id);


--
-- Name: documents documents_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.documents
    ADD CONSTRAINT documents_pkey PRIMARY KEY (name);


--
-- Name: embedding_queue embedding_queue_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.embedding_queue
    ADD CONSTRAINT embedding_queue_pkey PRIMARY KEY (entity_kind, entity_id);


--
-- Name: embeddings embeddings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.embeddings
    ADD CONSTRAINT embeddings_pkey PRIMARY KEY (entity_kind, entity_id);


--
-- Name: events_outbox events_outbox_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.events_outbox
    ADD CONSTRAINT events_outbox_pkey PRIMARY KEY (id);


--
-- Name: favorites favorites_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.favorites
    ADD CONSTRAINT favorites_pkey PRIMARY KEY (id);


--
-- Name: favorites favorites_workspace_id_user_id_kind_entity_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.favorites
    ADD CONSTRAINT favorites_workspace_id_user_id_kind_entity_id_key UNIQUE (workspace_id, user_id, kind, entity_id);


--
-- Name: files files_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.files
    ADD CONSTRAINT files_pkey PRIMARY KEY (id);


--
-- Name: funding_periods funding_periods_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.funding_periods
    ADD CONSTRAINT funding_periods_pkey PRIMARY KEY (month);


--
-- Name: github_app_installations github_app_installations_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_app_installations
    ADD CONSTRAINT github_app_installations_pkey PRIMARY KEY (installation_id);


--
-- Name: github_app_installations github_app_installations_workspace_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_app_installations
    ADD CONSTRAINT github_app_installations_workspace_id_key UNIQUE (workspace_id);


--
-- Name: github_comment_links github_comment_links_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_comment_links
    ADD CONSTRAINT github_comment_links_pkey PRIMARY KEY (comment_id);


--
-- Name: github_comment_links github_comment_links_workspace_id_github_comment_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_comment_links
    ADD CONSTRAINT github_comment_links_workspace_id_github_comment_id_key UNIQUE (workspace_id, github_comment_id);


--
-- Name: github_installation_repositories github_installation_repositories_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_installation_repositories
    ADD CONSTRAINT github_installation_repositories_pkey PRIMARY KEY (installation_id, repository);


--
-- Name: github_issue_links github_issue_links_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_issue_links
    ADD CONSTRAINT github_issue_links_pkey PRIMARY KEY (work_item_id);


--
-- Name: github_issue_mappings github_issue_mappings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_issue_mappings
    ADD CONSTRAINT github_issue_mappings_pkey PRIMARY KEY (id);


--
-- Name: github_issue_mappings github_issue_mappings_project_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_issue_mappings
    ADD CONSTRAINT github_issue_mappings_project_id_key UNIQUE (project_id);


--
-- Name: github_pending_comments github_pending_comments_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_pending_comments
    ADD CONSTRAINT github_pending_comments_pkey PRIMARY KEY (id);


--
-- Name: github_project_settings github_project_settings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_project_settings
    ADD CONSTRAINT github_project_settings_pkey PRIMARY KEY (project_id);


--
-- Name: github_pull_requests github_pull_requests_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_pull_requests
    ADD CONSTRAINT github_pull_requests_pkey PRIMARY KEY (id);


--
-- Name: github_repositories github_repositories_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_repositories
    ADD CONSTRAINT github_repositories_pkey PRIMARY KEY (id);


--
-- Name: github_viewed_files github_viewed_files_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_viewed_files
    ADD CONSTRAINT github_viewed_files_pkey PRIMARY KEY (user_id, workspace_id, repository, number, path);


--
-- Name: goose_db_version goose_db_version_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.goose_db_version
    ADD CONSTRAINT goose_db_version_pkey PRIMARY KEY (id);


--
-- Name: import_records import_records_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.import_records
    ADD CONSTRAINT import_records_pkey PRIMARY KEY (import_id, entity_type, entity_id);


--
-- Name: imports imports_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.imports
    ADD CONSTRAINT imports_pkey PRIMARY KEY (id);


--
-- Name: initiative_modules initiative_modules_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_modules
    ADD CONSTRAINT initiative_modules_pkey PRIMARY KEY (initiative_id, module_id);


--
-- Name: initiative_projects initiative_projects_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_projects
    ADD CONSTRAINT initiative_projects_pkey PRIMARY KEY (initiative_id, project_id);


--
-- Name: initiative_resources initiative_resources_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_resources
    ADD CONSTRAINT initiative_resources_pkey PRIMARY KEY (id);


--
-- Name: initiatives initiatives_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiatives
    ADD CONSTRAINT initiatives_pkey PRIMARY KEY (id);


--
-- Name: initiatives initiatives_workspace_id_name_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiatives
    ADD CONSTRAINT initiatives_workspace_id_name_key UNIQUE (workspace_id, name);


--
-- Name: intake_email_settings intake_email_settings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_email_settings
    ADD CONSTRAINT intake_email_settings_pkey PRIMARY KEY (workspace_id);


--
-- Name: intake_messages intake_messages_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_messages
    ADD CONSTRAINT intake_messages_pkey PRIMARY KEY (id);


--
-- Name: intake_outbox intake_outbox_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_outbox
    ADD CONSTRAINT intake_outbox_pkey PRIMARY KEY (id);


--
-- Name: intake_threads intake_threads_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_threads
    ADD CONSTRAINT intake_threads_pkey PRIMARY KEY (id);


--
-- Name: intake_threads intake_threads_reply_token_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_threads
    ADD CONSTRAINT intake_threads_reply_token_key UNIQUE (reply_token);


--
-- Name: integrations integrations_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.integrations
    ADD CONSTRAINT integrations_pkey PRIMARY KEY (id);


--
-- Name: integrations integrations_workspace_id_kind_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.integrations
    ADD CONSTRAINT integrations_workspace_id_kind_key UNIQUE (workspace_id, kind);


--
-- Name: labels labels_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.labels
    ADD CONSTRAINT labels_pkey PRIMARY KEY (id);


--
-- Name: labels labels_project_id_name_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.labels
    ADD CONSTRAINT labels_project_id_name_key UNIQUE (project_id, name);


--
-- Name: loop_audit loop_audit_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_audit
    ADD CONSTRAINT loop_audit_pkey PRIMARY KEY (id);


--
-- Name: loop_runs loop_runs_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_runs
    ADD CONSTRAINT loop_runs_pkey PRIMARY KEY (id);


--
-- Name: loop_templates loop_templates_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_templates
    ADD CONSTRAINT loop_templates_pkey PRIMARY KEY (id);


--
-- Name: loop_trigger_marks loop_trigger_marks_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_trigger_marks
    ADD CONSTRAINT loop_trigger_marks_pkey PRIMARY KEY (loop_id, mark);


--
-- Name: loop_versions loop_versions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_versions
    ADD CONSTRAINT loop_versions_pkey PRIMARY KEY (loop_id, version);


--
-- Name: loops loops_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loops
    ADD CONSTRAINT loops_pkey PRIMARY KEY (id);


--
-- Name: loops loops_webhook_token_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loops
    ADD CONSTRAINT loops_webhook_token_key UNIQUE (webhook_token);


--
-- Name: milestones milestones_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.milestones
    ADD CONSTRAINT milestones_pkey PRIMARY KEY (id);


--
-- Name: module_members module_members_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.module_members
    ADD CONSTRAINT module_members_pkey PRIMARY KEY (module_id, user_id);


--
-- Name: module_resources module_resources_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.module_resources
    ADD CONSTRAINT module_resources_pkey PRIMARY KEY (id);


--
-- Name: modules modules_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.modules
    ADD CONSTRAINT modules_pkey PRIMARY KEY (id);


--
-- Name: notification_preferences notification_preferences_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.notification_preferences
    ADD CONSTRAINT notification_preferences_pkey PRIMARY KEY (workspace_id, user_id);


--
-- Name: notifications notifications_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.notifications
    ADD CONSTRAINT notifications_pkey PRIMARY KEY (id);


--
-- Name: oauth_clients oauth_clients_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_clients
    ADD CONSTRAINT oauth_clients_pkey PRIMARY KEY (id);


--
-- Name: oauth_codes oauth_codes_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_codes
    ADD CONSTRAINT oauth_codes_pkey PRIMARY KEY (code_hash);


--
-- Name: oauth_grants oauth_grants_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_grants
    ADD CONSTRAINT oauth_grants_pkey PRIMARY KEY (id);


--
-- Name: oauth_tokens oauth_tokens_access_hash_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_tokens
    ADD CONSTRAINT oauth_tokens_access_hash_key UNIQUE (access_hash);


--
-- Name: oauth_tokens oauth_tokens_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_tokens
    ADD CONSTRAINT oauth_tokens_pkey PRIMARY KEY (id);


--
-- Name: oauth_tokens oauth_tokens_refresh_hash_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_tokens
    ADD CONSTRAINT oauth_tokens_refresh_hash_key UNIQUE (refresh_hash);


--
-- Name: out_of_office out_of_office_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.out_of_office
    ADD CONSTRAINT out_of_office_pkey PRIMARY KEY (id);


--
-- Name: page_comments page_comments_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.page_comments
    ADD CONSTRAINT page_comments_pkey PRIMARY KEY (id);


--
-- Name: page_versions page_versions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.page_versions
    ADD CONSTRAINT page_versions_pkey PRIMARY KEY (id);


--
-- Name: pages pages_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.pages
    ADD CONSTRAINT pages_pkey PRIMARY KEY (id);


--
-- Name: pages pages_public_token_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.pages
    ADD CONSTRAINT pages_public_token_key UNIQUE (public_token);


--
-- Name: project_members project_members_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.project_members
    ADD CONSTRAINT project_members_pkey PRIMARY KEY (project_id, user_id);


--
-- Name: project_rules project_rules_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.project_rules
    ADD CONSTRAINT project_rules_pkey PRIMARY KEY (project_id);


--
-- Name: projects projects_email_token_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_email_token_key UNIQUE (email_token);


--
-- Name: projects projects_intake_token_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_intake_token_key UNIQUE (intake_token);


--
-- Name: projects projects_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_pkey PRIMARY KEY (id);


--
-- Name: projects projects_workspace_id_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_workspace_id_id_key UNIQUE (workspace_id, id);


--
-- Name: projects projects_workspace_id_identifier_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_workspace_id_identifier_key UNIQUE (workspace_id, identifier);


--
-- Name: properties properties_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.properties
    ADD CONSTRAINT properties_pkey PRIMARY KEY (id);


--
-- Name: properties properties_project_id_name_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.properties
    ADD CONSTRAINT properties_project_id_name_key UNIQUE (project_id, name);


--
-- Name: push_subscriptions push_subscriptions_endpoint_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.push_subscriptions
    ADD CONSTRAINT push_subscriptions_endpoint_key UNIQUE (endpoint);


--
-- Name: push_subscriptions push_subscriptions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.push_subscriptions
    ADD CONSTRAINT push_subscriptions_pkey PRIMARY KEY (id);


--
-- Name: recurrences recurrences_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.recurrences
    ADD CONSTRAINT recurrences_pkey PRIMARY KEY (id);


--
-- Name: releases releases_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.releases
    ADD CONSTRAINT releases_pkey PRIMARY KEY (id);


--
-- Name: releases releases_project_id_name_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.releases
    ADD CONSTRAINT releases_project_id_name_key UNIQUE (project_id, name);


--
-- Name: reminders reminders_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.reminders
    ADD CONSTRAINT reminders_pkey PRIMARY KEY (id);


--
-- Name: saml_assertions saml_assertions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.saml_assertions
    ADD CONSTRAINT saml_assertions_pkey PRIMARY KEY (workspace_id, assertion_id);


--
-- Name: sessions sessions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (id);


--
-- Name: sessions sessions_token_hash_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sessions
    ADD CONSTRAINT sessions_token_hash_key UNIQUE (token_hash);


--
-- Name: sla_policies sla_policies_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sla_policies
    ADD CONSTRAINT sla_policies_pkey PRIMARY KEY (id);


--
-- Name: sla_settings sla_settings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sla_settings
    ADD CONSTRAINT sla_settings_pkey PRIMARY KEY (project_id);


--
-- Name: slack_installs slack_installs_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.slack_installs
    ADD CONSTRAINT slack_installs_pkey PRIMARY KEY (workspace_id);


--
-- Name: slack_installs slack_installs_team_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.slack_installs
    ADD CONSTRAINT slack_installs_team_id_key UNIQUE (team_id);


--
-- Name: sso_connections sso_connections_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sso_connections
    ADD CONSTRAINT sso_connections_pkey PRIMARY KEY (workspace_id);


--
-- Name: state_transitions state_transitions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.state_transitions
    ADD CONSTRAINT state_transitions_pkey PRIMARY KEY (project_id, from_state_id, to_state_id);


--
-- Name: states states_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.states
    ADD CONSTRAINT states_pkey PRIMARY KEY (id);


--
-- Name: states states_project_id_name_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.states
    ADD CONSTRAINT states_project_id_name_key UNIQUE (project_id, name);


--
-- Name: subscriptions subscriptions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.subscriptions
    ADD CONSTRAINT subscriptions_pkey PRIMARY KEY (id);


--
-- Name: subscriptions subscriptions_workspace_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.subscriptions
    ADD CONSTRAINT subscriptions_workspace_id_key UNIQUE (workspace_id);


--
-- Name: teamspace_members teamspace_members_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspace_members
    ADD CONSTRAINT teamspace_members_pkey PRIMARY KEY (teamspace_id, user_id);


--
-- Name: teamspace_projects teamspace_projects_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspace_projects
    ADD CONSTRAINT teamspace_projects_pkey PRIMARY KEY (teamspace_id, project_id);


--
-- Name: teamspaces teamspaces_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspaces
    ADD CONSTRAINT teamspaces_pkey PRIMARY KEY (id);


--
-- Name: teamspaces teamspaces_workspace_id_name_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspaces
    ADD CONSTRAINT teamspaces_workspace_id_name_key UNIQUE (workspace_id, name);


--
-- Name: templates templates_email_token_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.templates
    ADD CONSTRAINT templates_email_token_key UNIQUE (email_token);


--
-- Name: templates templates_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.templates
    ADD CONSTRAINT templates_pkey PRIMARY KEY (id);


--
-- Name: tokens tokens_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.tokens
    ADD CONSTRAINT tokens_pkey PRIMARY KEY (id);


--
-- Name: tokens tokens_token_hash_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.tokens
    ADD CONSTRAINT tokens_token_hash_key UNIQUE (token_hash);


--
-- Name: triage_rotation_members triage_rotation_members_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.triage_rotation_members
    ADD CONSTRAINT triage_rotation_members_pkey PRIMARY KEY (project_id, user_id);


--
-- Name: triage_settings triage_settings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.triage_settings
    ADD CONSTRAINT triage_settings_pkey PRIMARY KEY (project_id);


--
-- Name: update_comments update_comments_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_comments
    ADD CONSTRAINT update_comments_pkey PRIMARY KEY (id);


--
-- Name: update_reactions update_reactions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_reactions
    ADD CONSTRAINT update_reactions_pkey PRIMARY KEY (update_id, user_id, emoji);


--
-- Name: update_reminders update_reminders_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_reminders
    ADD CONSTRAINT update_reminders_pkey PRIMARY KEY (subject_id, user_id, due_on, stage);


--
-- Name: update_schedules update_schedules_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_schedules
    ADD CONSTRAINT update_schedules_pkey PRIMARY KEY (id);


--
-- Name: updates updates_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.updates
    ADD CONSTRAINT updates_pkey PRIMARY KEY (id);


--
-- Name: user_github_accounts user_github_accounts_github_user_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.user_github_accounts
    ADD CONSTRAINT user_github_accounts_github_user_id_key UNIQUE (github_user_id);


--
-- Name: user_github_accounts user_github_accounts_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.user_github_accounts
    ADD CONSTRAINT user_github_accounts_pkey PRIMARY KEY (user_id);


--
-- Name: users users_email_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.users
    ADD CONSTRAINT users_email_key UNIQUE (email);


--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);


--
-- Name: view_matches view_matches_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_matches
    ADD CONSTRAINT view_matches_pkey PRIMARY KEY (view_id, user_id, work_item_id);


--
-- Name: view_subscriptions view_subscriptions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_subscriptions
    ADD CONSTRAINT view_subscriptions_pkey PRIMARY KEY (view_id, user_id);


--
-- Name: views views_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.views
    ADD CONSTRAINT views_pkey PRIMARY KEY (id);


--
-- Name: webhook_deliveries webhook_deliveries_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_pkey PRIMARY KEY (id);


--
-- Name: webhooks webhooks_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.webhooks
    ADD CONSTRAINT webhooks_pkey PRIMARY KEY (id);


--
-- Name: work_item_aliases work_item_aliases_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_aliases
    ADD CONSTRAINT work_item_aliases_pkey PRIMARY KEY (project_id, sequence);


--
-- Name: work_item_assignees work_item_assignees_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_assignees
    ADD CONSTRAINT work_item_assignees_pkey PRIMARY KEY (work_item_id, user_id);


--
-- Name: work_item_drafts work_item_drafts_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_drafts
    ADD CONSTRAINT work_item_drafts_pkey PRIMARY KEY (id);


--
-- Name: work_item_labels work_item_labels_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_labels
    ADD CONSTRAINT work_item_labels_pkey PRIMARY KEY (work_item_id, label_id);


--
-- Name: work_item_links work_item_links_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_links
    ADD CONSTRAINT work_item_links_pkey PRIMARY KEY (id);


--
-- Name: work_item_links work_item_links_work_item_id_url_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_links
    ADD CONSTRAINT work_item_links_work_item_id_url_key UNIQUE (work_item_id, url);


--
-- Name: work_item_modules work_item_modules_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_modules
    ADD CONSTRAINT work_item_modules_pkey PRIMARY KEY (work_item_id, module_id);


--
-- Name: work_item_project_milestones work_item_project_milestones_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_project_milestones
    ADD CONSTRAINT work_item_project_milestones_pkey PRIMARY KEY (work_item_id);


--
-- Name: work_item_property_values work_item_property_values_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_property_values
    ADD CONSTRAINT work_item_property_values_pkey PRIMARY KEY (work_item_id, property_id);


--
-- Name: work_item_relations work_item_relations_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_relations
    ADD CONSTRAINT work_item_relations_pkey PRIMARY KEY (id);


--
-- Name: work_item_relations work_item_relations_work_item_id_related_id_relation_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_relations
    ADD CONSTRAINT work_item_relations_work_item_id_related_id_relation_key UNIQUE (work_item_id, related_id, relation);


--
-- Name: work_item_rule_marks work_item_rule_marks_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_rule_marks
    ADD CONSTRAINT work_item_rule_marks_pkey PRIMARY KEY (work_item_id, rule);


--
-- Name: work_item_state_history work_item_state_history_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_state_history
    ADD CONSTRAINT work_item_state_history_pkey PRIMARY KEY (id);


--
-- Name: work_item_subscriptions work_item_subscriptions_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_subscriptions
    ADD CONSTRAINT work_item_subscriptions_pkey PRIMARY KEY (work_item_id, user_id);


--
-- Name: work_item_types work_item_types_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_types
    ADD CONSTRAINT work_item_types_pkey PRIMARY KEY (id);


--
-- Name: work_item_types work_item_types_project_id_name_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_types
    ADD CONSTRAINT work_item_types_project_id_name_key UNIQUE (project_id, name);


--
-- Name: work_items work_items_intake_request_token_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_intake_request_token_key UNIQUE (intake_request_token);


--
-- Name: work_items work_items_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_pkey PRIMARY KEY (id);


--
-- Name: work_items work_items_project_id_sequence_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_project_id_sequence_key UNIQUE (project_id, sequence);


--
-- Name: worklogs worklogs_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.worklogs
    ADD CONSTRAINT worklogs_pkey PRIMARY KEY (id);


--
-- Name: workspace_audit_events workspace_audit_events_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_audit_events
    ADD CONSTRAINT workspace_audit_events_pkey PRIMARY KEY (id);


--
-- Name: workspace_funding workspace_funding_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_funding
    ADD CONSTRAINT workspace_funding_pkey PRIMARY KEY (workspace_id);


--
-- Name: workspace_invitations workspace_invitations_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_invitations
    ADD CONSTRAINT workspace_invitations_pkey PRIMARY KEY (id);


--
-- Name: workspace_invitations workspace_invitations_token_hash_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_invitations
    ADD CONSTRAINT workspace_invitations_token_hash_key UNIQUE (token_hash);


--
-- Name: workspace_members workspace_members_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_members
    ADD CONSTRAINT workspace_members_pkey PRIMARY KEY (id);


--
-- Name: workspace_members workspace_members_workspace_id_user_id_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_members
    ADD CONSTRAINT workspace_members_workspace_id_user_id_key UNIQUE (workspace_id, user_id);


--
-- Name: workspace_tracker_settings workspace_tracker_settings_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_tracker_settings
    ADD CONSTRAINT workspace_tracker_settings_pkey PRIMARY KEY (workspace_id);


--
-- Name: workspaces workspaces_pkey; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspaces
    ADD CONSTRAINT workspaces_pkey PRIMARY KEY (id);


--
-- Name: workspaces workspaces_slug_key; Type: CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspaces
    ADD CONSTRAINT workspaces_slug_key UNIQUE (slug);


--
-- Name: idx_activities_item_field; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_activities_item_field ON legacy.activities USING btree (work_item_id, field);


--
-- Name: idx_activities_work_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_activities_work_item ON legacy.activities USING btree (work_item_id, created_at);


--
-- Name: idx_admin_audit_events_created_at; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_admin_audit_events_created_at ON legacy.admin_audit_events USING btree (created_at);


--
-- Name: idx_admin_audit_events_workspace_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_admin_audit_events_workspace_id ON legacy.admin_audit_events USING btree (workspace_id);


--
-- Name: idx_agent_run_messages_pending; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_agent_run_messages_pending ON legacy.agent_run_messages USING btree (run_id, created_at) WHERE (delivered_at IS NULL);


--
-- Name: idx_agent_run_steps_run; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_agent_run_steps_run ON legacy.agent_run_steps USING btree (run_id, id);


--
-- Name: idx_agent_runs_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_agent_runs_item ON legacy.agent_runs USING btree (work_item_id, created_at DESC);


--
-- Name: idx_agent_runs_queue; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_agent_runs_queue ON legacy.agent_runs USING btree (agent_id, created_at) WHERE (status = 'queued'::text);


--
-- Name: idx_agents_oauth_client; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_agents_oauth_client ON legacy.agents USING btree (workspace_id, oauth_client_id) WHERE (oauth_client_id IS NOT NULL);


--
-- Name: idx_ai_credit_ledger_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_ai_credit_ledger_workspace ON legacy.ai_credit_ledger USING btree (workspace_id);


--
-- Name: idx_ai_digests_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_ai_digests_user ON legacy.ai_digests USING btree (user_id, workspace_id, created_at DESC);


--
-- Name: idx_ai_mentions_pending; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_ai_mentions_pending ON legacy.ai_mentions USING btree (created_at) WHERE (status = 'pending'::text);


--
-- Name: idx_ai_mentions_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_ai_mentions_user ON legacy.ai_mentions USING btree (user_id, created_at DESC);


--
-- Name: idx_ai_skills_name; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_ai_skills_name ON legacy.ai_skills USING btree (workspace_id, COALESCE(owner_id, ''::text), name);


--
-- Name: idx_ai_suggestions_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_ai_suggestions_project ON legacy.ai_suggestions USING btree (project_id, status);


--
-- Name: idx_ai_topups_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_ai_topups_workspace ON legacy.ai_topups USING btree (workspace_id, created_at DESC);


--
-- Name: idx_ai_usage_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_ai_usage_workspace ON legacy.ai_usage USING btree (workspace_id, created_at DESC);


--
-- Name: idx_api_tokens_user_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_api_tokens_user_id ON legacy.api_tokens USING btree (user_id);


--
-- Name: idx_api_tokens_workspace_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_api_tokens_workspace_id ON legacy.api_tokens USING btree (workspace_id);


--
-- Name: idx_attachments_work_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_attachments_work_item ON legacy.attachments USING btree (work_item_id);


--
-- Name: idx_automations_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_automations_project ON legacy.automations USING btree (project_id) WHERE active;


--
-- Name: idx_channels_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_channels_workspace ON legacy.channels USING btree (workspace_id);


--
-- Name: idx_comments_work_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_comments_work_item ON legacy.comments USING btree (work_item_id, created_at);


--
-- Name: idx_contributions_paid; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_contributions_paid ON legacy.contributions USING btree (paid_at) WHERE (status = 'paid'::text);


--
-- Name: idx_contributions_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_contributions_workspace ON legacy.contributions USING btree (workspace_id, created_at DESC);


--
-- Name: idx_customer_requests_customer; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_customer_requests_customer ON legacy.customer_requests USING btree (customer_id, created_at);


--
-- Name: idx_customer_requests_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_customer_requests_item ON legacy.customer_requests USING btree (work_item_id);


--
-- Name: idx_customer_requests_module; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_customer_requests_module ON legacy.customer_requests USING btree (module_id);


--
-- Name: idx_customers_domain; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_customers_domain ON legacy.customers USING btree (workspace_id, domain) WHERE (domain <> ''::text);


--
-- Name: idx_cycles_auto_index; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_cycles_auto_index ON legacy.cycles USING btree (project_id, auto_index) WHERE (auto_index IS NOT NULL);


--
-- Name: idx_cycles_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_cycles_project ON legacy.cycles USING btree (project_id);


--
-- Name: idx_dashboard_widgets_dashboard; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_dashboard_widgets_dashboard ON legacy.dashboard_widgets USING btree (dashboard_id, "position");


--
-- Name: idx_dashboards_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_dashboards_project ON legacy.dashboards USING btree (project_id) WHERE (project_id IS NOT NULL);


--
-- Name: idx_dashboards_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_dashboards_workspace ON legacy.dashboards USING btree (workspace_id, scope);


--
-- Name: idx_embedding_queue_due; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_embedding_queue_due ON legacy.embedding_queue USING btree (next_attempt_at);


--
-- Name: idx_embedding_queue_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_embedding_queue_workspace ON legacy.embedding_queue USING btree (workspace_id);


--
-- Name: idx_embeddings_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_embeddings_workspace ON legacy.embeddings USING btree (workspace_id, model);


--
-- Name: idx_events_outbox_pending; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_events_outbox_pending ON legacy.events_outbox USING btree (id) WHERE (processed_at IS NULL);


--
-- Name: idx_favorites_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_favorites_user ON legacy.favorites USING btree (user_id, workspace_id, "position");


--
-- Name: idx_files_owner; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_files_owner ON legacy.files USING btree (owner_type, owner_id);


--
-- Name: idx_files_owner_type; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_files_owner_type ON legacy.files USING btree (owner_type, owner_id, type) WHERE (type = 'avatar'::text);


--
-- Name: idx_files_user_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_files_user_id ON legacy.files USING btree (user_id);


--
-- Name: idx_github_installation_repositories_name; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_github_installation_repositories_name ON legacy.github_installation_repositories USING btree (lower(repository));


--
-- Name: idx_github_issue_links_issue; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_github_issue_links_issue ON legacy.github_issue_links USING btree (workspace_id, lower(repository), issue_number);


--
-- Name: idx_github_issue_mappings_repository; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_github_issue_mappings_repository ON legacy.github_issue_mappings USING btree (workspace_id, lower(repository));


--
-- Name: idx_github_pending_comments_review; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_github_pending_comments_review ON legacy.github_pending_comments USING btree (user_id, workspace_id, repository, number);


--
-- Name: idx_github_pull_requests_author; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_github_pull_requests_author ON legacy.github_pull_requests USING btree (workspace_id, lower(author_login));


--
-- Name: idx_github_pull_requests_number; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_github_pull_requests_number ON legacy.github_pull_requests USING btree (workspace_id, lower(repository), number);


--
-- Name: idx_github_repositories_name; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_github_repositories_name ON legacy.github_repositories USING btree (workspace_id, lower(repository));


--
-- Name: idx_github_repositories_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_github_repositories_project ON legacy.github_repositories USING btree (project_id);


--
-- Name: idx_imports_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_imports_workspace ON legacy.imports USING btree (workspace_id, created_at);


--
-- Name: idx_initiative_modules_module; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_initiative_modules_module ON legacy.initiative_modules USING btree (module_id);


--
-- Name: idx_initiative_resources_initiative; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_initiative_resources_initiative ON legacy.initiative_resources USING btree (initiative_id, created_at);


--
-- Name: idx_intake_messages_comment; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_intake_messages_comment ON legacy.intake_messages USING btree (comment_id);


--
-- Name: idx_intake_messages_external; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_intake_messages_external ON legacy.intake_messages USING btree (workspace_id, external_id) WHERE (external_id <> ''::text);


--
-- Name: idx_intake_messages_out; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_intake_messages_out ON legacy.intake_messages USING btree (thread_id, comment_id) WHERE ((direction = 'out'::text) AND (comment_id IS NOT NULL));


--
-- Name: idx_intake_messages_sender; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_intake_messages_sender ON legacy.intake_messages USING btree (workspace_id, sender, created_at) WHERE (direction = 'in'::text);


--
-- Name: idx_intake_outbox_dedup; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_intake_outbox_dedup ON legacy.intake_outbox USING btree (kind, dedup_key) WHERE (dedup_key <> ''::text);


--
-- Name: idx_intake_outbox_due; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_intake_outbox_due ON legacy.intake_outbox USING btree (next_attempt_at) WHERE ((done_at IS NULL) AND (failed_at IS NULL));


--
-- Name: idx_intake_threads_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_intake_threads_item ON legacy.intake_threads USING btree (work_item_id);


--
-- Name: idx_intake_threads_slack; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_intake_threads_slack ON legacy.intake_threads USING btree (slack_channel, slack_thread_ts) WHERE (source = 'slack'::text);


--
-- Name: idx_labels_parent; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_labels_parent ON legacy.labels USING btree (parent_id);


--
-- Name: idx_loop_audit_loop; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_loop_audit_loop ON legacy.loop_audit USING btree (loop_id, created_at DESC);


--
-- Name: idx_loop_runs_loop; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_loop_runs_loop ON legacy.loop_runs USING btree (loop_id, created_at DESC);


--
-- Name: idx_loop_runs_queue; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_loop_runs_queue ON legacy.loop_runs USING btree (created_at) WHERE (status = 'queued'::text);


--
-- Name: idx_loop_templates_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_loop_templates_workspace ON legacy.loop_templates USING btree (workspace_id, name);


--
-- Name: idx_loops_dispatch; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_loops_dispatch ON legacy.loops USING btree (workspace_id, trigger_kind) WHERE active;


--
-- Name: idx_loops_due; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_loops_due ON legacy.loops USING btree (next_run_at) WHERE (active AND (next_run_at IS NOT NULL));


--
-- Name: idx_loops_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_loops_workspace ON legacy.loops USING btree (workspace_id, project_id);


--
-- Name: idx_milestones_module; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_milestones_module ON legacy.milestones USING btree (module_id, "position");


--
-- Name: idx_milestones_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_milestones_project ON legacy.milestones USING btree (project_id, "position") WHERE (module_id IS NULL);


--
-- Name: idx_module_members_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_module_members_user ON legacy.module_members USING btree (user_id);


--
-- Name: idx_module_resources_module; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_module_resources_module ON legacy.module_resources USING btree (module_id, created_at);


--
-- Name: idx_modules_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_modules_project ON legacy.modules USING btree (project_id);


--
-- Name: idx_notifications_unpushed; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_notifications_unpushed ON legacy.notifications USING btree (created_at) WHERE (pushed_at IS NULL);


--
-- Name: idx_notifications_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_notifications_user ON legacy.notifications USING btree (user_id, workspace_id, created_at DESC);


--
-- Name: idx_oauth_codes_expires_at; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_oauth_codes_expires_at ON legacy.oauth_codes USING btree (expires_at);


--
-- Name: idx_oauth_grants_client_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_oauth_grants_client_id ON legacy.oauth_grants USING btree (client_id);


--
-- Name: idx_oauth_grants_user_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_oauth_grants_user_id ON legacy.oauth_grants USING btree (user_id);


--
-- Name: idx_oauth_tokens_grant_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_oauth_tokens_grant_id ON legacy.oauth_tokens USING btree (grant_id);


--
-- Name: idx_out_of_office_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_out_of_office_user ON legacy.out_of_office USING btree (workspace_id, user_id, ends_on);


--
-- Name: idx_page_comments_page; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_page_comments_page ON legacy.page_comments USING btree (page_id, created_at);


--
-- Name: idx_page_versions_page; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_page_versions_page ON legacy.page_versions USING btree (page_id, created_at DESC);


--
-- Name: idx_pages_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_pages_project ON legacy.pages USING btree (project_id);


--
-- Name: idx_pages_search; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_pages_search ON legacy.pages USING gin (search);


--
-- Name: idx_pages_wiki; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_pages_wiki ON legacy.pages USING btree (workspace_id) WHERE (project_id IS NULL);


--
-- Name: idx_project_members_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_project_members_user ON legacy.project_members USING btree (user_id);


--
-- Name: idx_projects_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_projects_workspace ON legacy.projects USING btree (workspace_id);


--
-- Name: idx_push_subscriptions_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_push_subscriptions_user ON legacy.push_subscriptions USING btree (user_id, created_at);


--
-- Name: idx_recurrences_due; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_recurrences_due ON legacy.recurrences USING btree (next_run) WHERE active;


--
-- Name: idx_reminders_due; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_reminders_due ON legacy.reminders USING btree (remind_at) WHERE (sent_at IS NULL);


--
-- Name: idx_reminders_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_reminders_user ON legacy.reminders USING btree (user_id, workspace_id, remind_at);


--
-- Name: idx_sessions_expires_at; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_sessions_expires_at ON legacy.sessions USING btree (expires_at);


--
-- Name: idx_sessions_impersonator_user_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_sessions_impersonator_user_id ON legacy.sessions USING btree (impersonator_user_id);


--
-- Name: idx_sessions_user_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_sessions_user_id ON legacy.sessions USING btree (user_id);


--
-- Name: idx_sla_policies_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_sla_policies_project ON legacy.sla_policies USING btree (project_id, "position");


--
-- Name: idx_state_history_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_state_history_item ON legacy.work_item_state_history USING btree (work_item_id, entered_at, id);


--
-- Name: idx_subscriptions_provider; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_subscriptions_provider ON legacy.subscriptions USING btree (provider);


--
-- Name: idx_subscriptions_status; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_subscriptions_status ON legacy.subscriptions USING btree (status);


--
-- Name: idx_subscriptions_workspace_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_subscriptions_workspace_id ON legacy.subscriptions USING btree (workspace_id);


--
-- Name: idx_tokens_expires_at; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_tokens_expires_at ON legacy.tokens USING btree (expires_at);


--
-- Name: idx_tokens_user_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_tokens_user_id ON legacy.tokens USING btree (user_id);


--
-- Name: idx_update_comments_update; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_update_comments_update ON legacy.update_comments USING btree (update_id, created_at);


--
-- Name: idx_update_schedules_module; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_update_schedules_module ON legacy.update_schedules USING btree (module_id) WHERE (module_id IS NOT NULL);


--
-- Name: idx_update_schedules_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_update_schedules_workspace ON legacy.update_schedules USING btree (workspace_id) WHERE (module_id IS NULL);


--
-- Name: idx_update_subscriptions_initiative; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_update_subscriptions_initiative ON legacy.update_subscriptions USING btree (user_id, initiative_id) WHERE (initiative_id IS NOT NULL);


--
-- Name: idx_update_subscriptions_module; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX idx_update_subscriptions_module ON legacy.update_subscriptions USING btree (user_id, module_id) WHERE (module_id IS NOT NULL);


--
-- Name: idx_updates_initiative; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_updates_initiative ON legacy.updates USING btree (initiative_id, created_at DESC) WHERE (initiative_id IS NOT NULL);


--
-- Name: idx_updates_module; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_updates_module ON legacy.updates USING btree (module_id, created_at DESC) WHERE (module_id IS NOT NULL);


--
-- Name: idx_updates_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_updates_workspace ON legacy.updates USING btree (workspace_id, created_at DESC);


--
-- Name: idx_users_passwordless; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_users_passwordless ON legacy.users USING btree (id) WHERE (password_hash IS NULL);


--
-- Name: idx_view_subscriptions_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_view_subscriptions_project ON legacy.view_subscriptions USING btree (project_id);


--
-- Name: idx_views_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_views_project ON legacy.views USING btree (project_id);


--
-- Name: idx_webhook_deliveries_due; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_webhook_deliveries_due ON legacy.webhook_deliveries USING btree (next_attempt_at) WHERE (state = 'retrying'::text);


--
-- Name: idx_webhook_deliveries_webhook; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_webhook_deliveries_webhook ON legacy.webhook_deliveries USING btree (webhook_id, id DESC);


--
-- Name: idx_work_item_aliases_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_aliases_item ON legacy.work_item_aliases USING btree (work_item_id);


--
-- Name: idx_work_item_assignees_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_assignees_user ON legacy.work_item_assignees USING btree (user_id);


--
-- Name: idx_work_item_drafts_updated; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_drafts_updated ON legacy.work_item_drafts USING btree (updated_at);


--
-- Name: idx_work_item_drafts_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_drafts_user ON legacy.work_item_drafts USING btree (user_id, workspace_id, updated_at DESC);


--
-- Name: idx_work_item_labels_label; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_labels_label ON legacy.work_item_labels USING btree (label_id);


--
-- Name: idx_work_item_links_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_links_item ON legacy.work_item_links USING btree (work_item_id);


--
-- Name: idx_work_item_modules_milestone; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_modules_milestone ON legacy.work_item_modules USING btree (milestone_id) WHERE (milestone_id IS NOT NULL);


--
-- Name: idx_work_item_modules_module; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_modules_module ON legacy.work_item_modules USING btree (module_id);


--
-- Name: idx_work_item_project_milestones_milestone; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_project_milestones_milestone ON legacy.work_item_project_milestones USING btree (milestone_id);


--
-- Name: idx_work_item_subscriptions_user; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_item_subscriptions_user ON legacy.work_item_subscriptions USING btree (user_id) WHERE subscribed;


--
-- Name: idx_work_items_cycle; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_cycle ON legacy.work_items USING btree (cycle_id);


--
-- Name: idx_work_items_delegate; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_delegate ON legacy.work_items USING btree (delegate_id) WHERE (delegate_id IS NOT NULL);


--
-- Name: idx_work_items_parent; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_parent ON legacy.work_items USING btree (parent_id);


--
-- Name: idx_work_items_project; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_project ON legacy.work_items USING btree (project_id, state_id);


--
-- Name: idx_work_items_search; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_search ON legacy.work_items USING gin (search);


--
-- Name: idx_work_items_sla_open; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_sla_open ON legacy.work_items USING btree (sla_due_at) WHERE (sla_status = ANY (ARRAY['on_track'::text, 'at_risk'::text]));


--
-- Name: idx_work_items_title_trgm; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_title_trgm ON legacy.work_items USING gin (title legacy.gin_trgm_ops);


--
-- Name: idx_work_items_workspace; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_workspace ON legacy.work_items USING btree (workspace_id);


--
-- Name: idx_work_items_workspace_completed; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_workspace_completed ON legacy.work_items USING btree (workspace_id, completed_at) WHERE (completed_at IS NOT NULL);


--
-- Name: idx_work_items_workspace_created; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_work_items_workspace_created ON legacy.work_items USING btree (workspace_id, created_at);


--
-- Name: idx_worklogs_item; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_worklogs_item ON legacy.worklogs USING btree (work_item_id);


--
-- Name: idx_workspace_audit_events_action; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspace_audit_events_action ON legacy.workspace_audit_events USING btree (workspace_id, action, created_at);


--
-- Name: idx_workspace_audit_events_workspace_created; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspace_audit_events_workspace_created ON legacy.workspace_audit_events USING btree (workspace_id, created_at);


--
-- Name: idx_workspace_invitations_email; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspace_invitations_email ON legacy.workspace_invitations USING btree (email);


--
-- Name: idx_workspace_invitations_expires_at; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspace_invitations_expires_at ON legacy.workspace_invitations USING btree (expires_at);


--
-- Name: idx_workspace_invitations_pending; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspace_invitations_pending ON legacy.workspace_invitations USING btree (workspace_id, accepted_at, revoked_at, expires_at);


--
-- Name: idx_workspace_invitations_workspace_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspace_invitations_workspace_id ON legacy.workspace_invitations USING btree (workspace_id);


--
-- Name: idx_workspace_members_user_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspace_members_user_id ON legacy.workspace_members USING btree (user_id);


--
-- Name: idx_workspace_members_workspace_id; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspace_members_workspace_id ON legacy.workspace_members USING btree (workspace_id);


--
-- Name: idx_workspace_members_workspace_role; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspace_members_workspace_role ON legacy.workspace_members USING btree (workspace_id, role);


--
-- Name: idx_workspaces_slug; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX idx_workspaces_slug ON legacy.workspaces USING btree (slug);


--
-- Name: saml_assertions_expires_at; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX saml_assertions_expires_at ON legacy.saml_assertions USING btree (expires_at);


--
-- Name: webhook_delivery_pending; Type: INDEX; Schema: legacy; Owner: -
--

CREATE INDEX webhook_delivery_pending ON legacy.webhook_deliveries USING btree (id) WHERE ((state = 'pending'::text) AND durably_queued);


--
-- Name: webhook_original_delivery_key; Type: INDEX; Schema: legacy; Owner: -
--

CREATE UNIQUE INDEX webhook_original_delivery_key ON legacy.webhook_deliveries USING btree (webhook_id, event_id) WHERE ((event_id IS NOT NULL) AND (redelivery_of IS NULL));


--
-- Name: work_items work_items_state_history; Type: TRIGGER; Schema: legacy; Owner: -
--

CREATE TRIGGER work_items_state_history AFTER INSERT OR UPDATE OF state_id ON legacy.work_items FOR EACH ROW EXECUTE FUNCTION legacy.record_work_item_state();


--
-- Name: workspace_audit_events workspace_audit_events_append_only; Type: TRIGGER; Schema: legacy; Owner: -
--

CREATE TRIGGER workspace_audit_events_append_only BEFORE DELETE OR UPDATE ON legacy.workspace_audit_events FOR EACH ROW EXECUTE FUNCTION legacy.protect_workspace_audit_events();


--
-- Name: activities activities_actor_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.activities
    ADD CONSTRAINT activities_actor_id_fkey FOREIGN KEY (actor_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: activities activities_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.activities
    ADD CONSTRAINT activities_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: activities activities_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.activities
    ADD CONSTRAINT activities_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: activities activities_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.activities
    ADD CONSTRAINT activities_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: agent_run_messages agent_run_messages_author_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_run_messages
    ADD CONSTRAINT agent_run_messages_author_id_fkey FOREIGN KEY (author_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: agent_run_messages agent_run_messages_run_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_run_messages
    ADD CONSTRAINT agent_run_messages_run_id_fkey FOREIGN KEY (run_id) REFERENCES legacy.agent_runs(id) ON DELETE CASCADE;


--
-- Name: agent_run_steps agent_run_steps_author_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_run_steps
    ADD CONSTRAINT agent_run_steps_author_id_fkey FOREIGN KEY (author_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: agent_run_steps agent_run_steps_run_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_run_steps
    ADD CONSTRAINT agent_run_steps_run_id_fkey FOREIGN KEY (run_id) REFERENCES legacy.agent_runs(id) ON DELETE CASCADE;


--
-- Name: agent_runs agent_runs_agent_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_runs
    ADD CONSTRAINT agent_runs_agent_id_fkey FOREIGN KEY (agent_id) REFERENCES legacy.agents(id) ON DELETE CASCADE;


--
-- Name: agent_runs agent_runs_requested_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_runs
    ADD CONSTRAINT agent_runs_requested_by_fkey FOREIGN KEY (requested_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: agent_runs agent_runs_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_runs
    ADD CONSTRAINT agent_runs_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: agent_runs agent_runs_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agent_runs
    ADD CONSTRAINT agent_runs_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: agents agents_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agents
    ADD CONSTRAINT agents_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: agents agents_oauth_client_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agents
    ADD CONSTRAINT agents_oauth_client_id_fkey FOREIGN KEY (oauth_client_id) REFERENCES legacy.oauth_clients(id) ON DELETE SET NULL;


--
-- Name: agents agents_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agents
    ADD CONSTRAINT agents_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: agents agents_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.agents
    ADD CONSTRAINT agents_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_credit_ledger ai_credit_ledger_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_credit_ledger
    ADD CONSTRAINT ai_credit_ledger_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_digest_settings ai_digest_settings_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_digest_settings
    ADD CONSTRAINT ai_digest_settings_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: ai_digest_settings ai_digest_settings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_digest_settings
    ADD CONSTRAINT ai_digest_settings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_digests ai_digests_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_digests
    ADD CONSTRAINT ai_digests_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: ai_digests ai_digests_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_digests
    ADD CONSTRAINT ai_digests_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_guidance ai_guidance_updated_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_guidance
    ADD CONSTRAINT ai_guidance_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: ai_guidance ai_guidance_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_guidance
    ADD CONSTRAINT ai_guidance_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_mentions ai_mentions_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_mentions
    ADD CONSTRAINT ai_mentions_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: ai_mentions ai_mentions_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_mentions
    ADD CONSTRAINT ai_mentions_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_settings ai_settings_updated_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_settings
    ADD CONSTRAINT ai_settings_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: ai_settings ai_settings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_settings
    ADD CONSTRAINT ai_settings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_skills ai_skills_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_skills
    ADD CONSTRAINT ai_skills_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: ai_skills ai_skills_owner_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_skills
    ADD CONSTRAINT ai_skills_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: ai_skills ai_skills_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_skills
    ADD CONSTRAINT ai_skills_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_spend_limits ai_spend_limits_updated_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_spend_limits
    ADD CONSTRAINT ai_spend_limits_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: ai_spend_limits ai_spend_limits_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_spend_limits
    ADD CONSTRAINT ai_spend_limits_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_suggestions ai_suggestions_decided_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_suggestions
    ADD CONSTRAINT ai_suggestions_decided_by_fkey FOREIGN KEY (decided_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: ai_suggestions ai_suggestions_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_suggestions
    ADD CONSTRAINT ai_suggestions_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: ai_suggestions ai_suggestions_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_suggestions
    ADD CONSTRAINT ai_suggestions_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: ai_suggestions ai_suggestions_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_suggestions
    ADD CONSTRAINT ai_suggestions_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_topups ai_topups_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_topups
    ADD CONSTRAINT ai_topups_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: ai_topups ai_topups_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_topups
    ADD CONSTRAINT ai_topups_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_triage_runs ai_triage_runs_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_triage_runs
    ADD CONSTRAINT ai_triage_runs_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: ai_triage_runs ai_triage_runs_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_triage_runs
    ADD CONSTRAINT ai_triage_runs_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_triage_settings ai_triage_settings_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_triage_settings
    ADD CONSTRAINT ai_triage_settings_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: ai_triage_settings ai_triage_settings_updated_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_triage_settings
    ADD CONSTRAINT ai_triage_settings_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: ai_triage_settings ai_triage_settings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_triage_settings
    ADD CONSTRAINT ai_triage_settings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: ai_usage ai_usage_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_usage
    ADD CONSTRAINT ai_usage_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: ai_usage ai_usage_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.ai_usage
    ADD CONSTRAINT ai_usage_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: api_tokens api_tokens_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.api_tokens
    ADD CONSTRAINT api_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: api_tokens api_tokens_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.api_tokens
    ADD CONSTRAINT api_tokens_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: attachments attachments_uploaded_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.attachments
    ADD CONSTRAINT attachments_uploaded_by_fkey FOREIGN KEY (uploaded_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: attachments attachments_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.attachments
    ADD CONSTRAINT attachments_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: attachments attachments_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.attachments
    ADD CONSTRAINT attachments_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: automations automations_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.automations
    ADD CONSTRAINT automations_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: automations automations_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.automations
    ADD CONSTRAINT automations_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: automations automations_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.automations
    ADD CONSTRAINT automations_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: calendar_feeds calendar_feeds_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.calendar_feeds
    ADD CONSTRAINT calendar_feeds_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: calendar_feeds calendar_feeds_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.calendar_feeds
    ADD CONSTRAINT calendar_feeds_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: channels channels_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.channels
    ADD CONSTRAINT channels_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: channels channels_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.channels
    ADD CONSTRAINT channels_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: comments comments_author_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.comments
    ADD CONSTRAINT comments_author_id_fkey FOREIGN KEY (author_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: comments comments_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.comments
    ADD CONSTRAINT comments_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: comments comments_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.comments
    ADD CONSTRAINT comments_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: contributions contributions_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.contributions
    ADD CONSTRAINT contributions_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: contributions contributions_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.contributions
    ADD CONSTRAINT contributions_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: customer_requests customer_requests_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.customer_requests
    ADD CONSTRAINT customer_requests_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: customer_requests customer_requests_customer_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.customer_requests
    ADD CONSTRAINT customer_requests_customer_id_fkey FOREIGN KEY (customer_id) REFERENCES legacy.customers(id) ON DELETE CASCADE;


--
-- Name: customer_requests customer_requests_module_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.customer_requests
    ADD CONSTRAINT customer_requests_module_id_fkey FOREIGN KEY (module_id) REFERENCES legacy.modules(id) ON DELETE CASCADE;


--
-- Name: customer_requests customer_requests_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.customer_requests
    ADD CONSTRAINT customer_requests_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: customer_requests customer_requests_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.customer_requests
    ADD CONSTRAINT customer_requests_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: customers customers_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.customers
    ADD CONSTRAINT customers_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: cycle_schedules cycle_schedules_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.cycle_schedules
    ADD CONSTRAINT cycle_schedules_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: cycle_schedules cycle_schedules_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.cycle_schedules
    ADD CONSTRAINT cycle_schedules_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: cycles cycles_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.cycles
    ADD CONSTRAINT cycles_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: cycles cycles_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.cycles
    ADD CONSTRAINT cycles_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: cycles cycles_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.cycles
    ADD CONSTRAINT cycles_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: dashboard_widgets dashboard_widgets_dashboard_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.dashboard_widgets
    ADD CONSTRAINT dashboard_widgets_dashboard_id_fkey FOREIGN KEY (dashboard_id) REFERENCES legacy.dashboards(id) ON DELETE CASCADE;


--
-- Name: dashboards dashboards_owner_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.dashboards
    ADD CONSTRAINT dashboards_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: dashboards dashboards_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.dashboards
    ADD CONSTRAINT dashboards_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: dashboards dashboards_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.dashboards
    ADD CONSTRAINT dashboards_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: documents documents_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.documents
    ADD CONSTRAINT documents_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: embedding_queue embedding_queue_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.embedding_queue
    ADD CONSTRAINT embedding_queue_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: embeddings embeddings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.embeddings
    ADD CONSTRAINT embeddings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: events_outbox events_outbox_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.events_outbox
    ADD CONSTRAINT events_outbox_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: favorites favorites_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.favorites
    ADD CONSTRAINT favorites_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: favorites favorites_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.favorites
    ADD CONSTRAINT favorites_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: files files_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.files
    ADD CONSTRAINT files_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: github_app_installations github_app_installations_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_app_installations
    ADD CONSTRAINT github_app_installations_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: github_app_installations github_app_installations_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_app_installations
    ADD CONSTRAINT github_app_installations_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: github_comment_links github_comment_links_comment_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_comment_links
    ADD CONSTRAINT github_comment_links_comment_id_fkey FOREIGN KEY (comment_id) REFERENCES legacy.comments(id) ON DELETE CASCADE;


--
-- Name: github_comment_links github_comment_links_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_comment_links
    ADD CONSTRAINT github_comment_links_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: github_installation_repositories github_installation_repositories_installation_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_installation_repositories
    ADD CONSTRAINT github_installation_repositories_installation_id_fkey FOREIGN KEY (installation_id) REFERENCES legacy.github_app_installations(installation_id) ON DELETE CASCADE;


--
-- Name: github_issue_links github_issue_links_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_issue_links
    ADD CONSTRAINT github_issue_links_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: github_issue_links github_issue_links_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_issue_links
    ADD CONSTRAINT github_issue_links_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: github_issue_mappings github_issue_mappings_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_issue_mappings
    ADD CONSTRAINT github_issue_mappings_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: github_issue_mappings github_issue_mappings_integration_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_issue_mappings
    ADD CONSTRAINT github_issue_mappings_integration_id_fkey FOREIGN KEY (integration_id) REFERENCES legacy.integrations(id) ON DELETE CASCADE;


--
-- Name: github_issue_mappings github_issue_mappings_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_issue_mappings
    ADD CONSTRAINT github_issue_mappings_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: github_issue_mappings github_issue_mappings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_issue_mappings
    ADD CONSTRAINT github_issue_mappings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: github_pending_comments github_pending_comments_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_pending_comments
    ADD CONSTRAINT github_pending_comments_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: github_pending_comments github_pending_comments_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_pending_comments
    ADD CONSTRAINT github_pending_comments_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: github_project_settings github_project_settings_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_project_settings
    ADD CONSTRAINT github_project_settings_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: github_project_settings github_project_settings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_project_settings
    ADD CONSTRAINT github_project_settings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: github_pull_requests github_pull_requests_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_pull_requests
    ADD CONSTRAINT github_pull_requests_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: github_repositories github_repositories_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_repositories
    ADD CONSTRAINT github_repositories_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: github_repositories github_repositories_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_repositories
    ADD CONSTRAINT github_repositories_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: github_repositories github_repositories_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_repositories
    ADD CONSTRAINT github_repositories_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: github_viewed_files github_viewed_files_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_viewed_files
    ADD CONSTRAINT github_viewed_files_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: github_viewed_files github_viewed_files_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.github_viewed_files
    ADD CONSTRAINT github_viewed_files_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: import_records import_records_import_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.import_records
    ADD CONSTRAINT import_records_import_id_fkey FOREIGN KEY (import_id) REFERENCES legacy.imports(id) ON DELETE CASCADE;


--
-- Name: imports imports_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.imports
    ADD CONSTRAINT imports_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: imports imports_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.imports
    ADD CONSTRAINT imports_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: initiative_modules initiative_modules_initiative_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_modules
    ADD CONSTRAINT initiative_modules_initiative_id_fkey FOREIGN KEY (initiative_id) REFERENCES legacy.initiatives(id) ON DELETE CASCADE;


--
-- Name: initiative_modules initiative_modules_module_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_modules
    ADD CONSTRAINT initiative_modules_module_id_fkey FOREIGN KEY (module_id) REFERENCES legacy.modules(id) ON DELETE CASCADE;


--
-- Name: initiative_projects initiative_projects_initiative_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_projects
    ADD CONSTRAINT initiative_projects_initiative_id_fkey FOREIGN KEY (initiative_id) REFERENCES legacy.initiatives(id) ON DELETE CASCADE;


--
-- Name: initiative_projects initiative_projects_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_projects
    ADD CONSTRAINT initiative_projects_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: initiative_resources initiative_resources_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_resources
    ADD CONSTRAINT initiative_resources_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: initiative_resources initiative_resources_initiative_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_resources
    ADD CONSTRAINT initiative_resources_initiative_id_fkey FOREIGN KEY (initiative_id) REFERENCES legacy.initiatives(id) ON DELETE CASCADE;


--
-- Name: initiative_resources initiative_resources_page_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_resources
    ADD CONSTRAINT initiative_resources_page_id_fkey FOREIGN KEY (page_id) REFERENCES legacy.pages(id) ON DELETE CASCADE;


--
-- Name: initiative_resources initiative_resources_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiative_resources
    ADD CONSTRAINT initiative_resources_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: initiatives initiatives_lead_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiatives
    ADD CONSTRAINT initiatives_lead_id_fkey FOREIGN KEY (lead_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: initiatives initiatives_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.initiatives
    ADD CONSTRAINT initiatives_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: intake_email_settings intake_email_settings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_email_settings
    ADD CONSTRAINT intake_email_settings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: intake_messages intake_messages_comment_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_messages
    ADD CONSTRAINT intake_messages_comment_id_fkey FOREIGN KEY (comment_id) REFERENCES legacy.comments(id) ON DELETE SET NULL;


--
-- Name: intake_messages intake_messages_thread_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_messages
    ADD CONSTRAINT intake_messages_thread_id_fkey FOREIGN KEY (thread_id) REFERENCES legacy.intake_threads(id) ON DELETE CASCADE;


--
-- Name: intake_messages intake_messages_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_messages
    ADD CONSTRAINT intake_messages_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: intake_outbox intake_outbox_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_outbox
    ADD CONSTRAINT intake_outbox_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: intake_threads intake_threads_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_threads
    ADD CONSTRAINT intake_threads_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: intake_threads intake_threads_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.intake_threads
    ADD CONSTRAINT intake_threads_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: integrations integrations_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.integrations
    ADD CONSTRAINT integrations_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: integrations integrations_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.integrations
    ADD CONSTRAINT integrations_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: labels labels_parent_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.labels
    ADD CONSTRAINT labels_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES legacy.labels(id) ON DELETE SET NULL;


--
-- Name: labels labels_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.labels
    ADD CONSTRAINT labels_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: labels labels_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.labels
    ADD CONSTRAINT labels_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: loop_audit loop_audit_loop_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_audit
    ADD CONSTRAINT loop_audit_loop_id_fkey FOREIGN KEY (loop_id) REFERENCES legacy.loops(id) ON DELETE CASCADE;


--
-- Name: loop_audit loop_audit_loop_run_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_audit
    ADD CONSTRAINT loop_audit_loop_run_id_fkey FOREIGN KEY (loop_run_id) REFERENCES legacy.loop_runs(id) ON DELETE CASCADE;


--
-- Name: loop_audit loop_audit_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_audit
    ADD CONSTRAINT loop_audit_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: loop_runs loop_runs_loop_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_runs
    ADD CONSTRAINT loop_runs_loop_id_fkey FOREIGN KEY (loop_id) REFERENCES legacy.loops(id) ON DELETE CASCADE;


--
-- Name: loop_runs loop_runs_requested_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_runs
    ADD CONSTRAINT loop_runs_requested_by_fkey FOREIGN KEY (requested_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: loop_runs loop_runs_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_runs
    ADD CONSTRAINT loop_runs_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE SET NULL;


--
-- Name: loop_runs loop_runs_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_runs
    ADD CONSTRAINT loop_runs_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: loop_templates loop_templates_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_templates
    ADD CONSTRAINT loop_templates_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: loop_templates loop_templates_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_templates
    ADD CONSTRAINT loop_templates_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: loop_trigger_marks loop_trigger_marks_loop_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_trigger_marks
    ADD CONSTRAINT loop_trigger_marks_loop_id_fkey FOREIGN KEY (loop_id) REFERENCES legacy.loops(id) ON DELETE CASCADE;


--
-- Name: loop_versions loop_versions_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_versions
    ADD CONSTRAINT loop_versions_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: loop_versions loop_versions_loop_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loop_versions
    ADD CONSTRAINT loop_versions_loop_id_fkey FOREIGN KEY (loop_id) REFERENCES legacy.loops(id) ON DELETE CASCADE;


--
-- Name: loops loops_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loops
    ADD CONSTRAINT loops_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: loops loops_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loops
    ADD CONSTRAINT loops_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: loops loops_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.loops
    ADD CONSTRAINT loops_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: milestones milestones_module_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.milestones
    ADD CONSTRAINT milestones_module_id_fkey FOREIGN KEY (module_id) REFERENCES legacy.modules(id) ON DELETE CASCADE;


--
-- Name: milestones milestones_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.milestones
    ADD CONSTRAINT milestones_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: milestones milestones_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.milestones
    ADD CONSTRAINT milestones_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: module_members module_members_module_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.module_members
    ADD CONSTRAINT module_members_module_id_fkey FOREIGN KEY (module_id) REFERENCES legacy.modules(id) ON DELETE CASCADE;


--
-- Name: module_members module_members_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.module_members
    ADD CONSTRAINT module_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: module_resources module_resources_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.module_resources
    ADD CONSTRAINT module_resources_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: module_resources module_resources_module_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.module_resources
    ADD CONSTRAINT module_resources_module_id_fkey FOREIGN KEY (module_id) REFERENCES legacy.modules(id) ON DELETE CASCADE;


--
-- Name: module_resources module_resources_page_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.module_resources
    ADD CONSTRAINT module_resources_page_id_fkey FOREIGN KEY (page_id) REFERENCES legacy.pages(id) ON DELETE CASCADE;


--
-- Name: module_resources module_resources_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.module_resources
    ADD CONSTRAINT module_resources_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: modules modules_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.modules
    ADD CONSTRAINT modules_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: modules modules_lead_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.modules
    ADD CONSTRAINT modules_lead_id_fkey FOREIGN KEY (lead_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: modules modules_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.modules
    ADD CONSTRAINT modules_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: modules modules_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.modules
    ADD CONSTRAINT modules_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: notification_preferences notification_preferences_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.notification_preferences
    ADD CONSTRAINT notification_preferences_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: notification_preferences notification_preferences_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.notification_preferences
    ADD CONSTRAINT notification_preferences_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: notifications notifications_actor_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.notifications
    ADD CONSTRAINT notifications_actor_id_fkey FOREIGN KEY (actor_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: notifications notifications_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.notifications
    ADD CONSTRAINT notifications_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: notifications notifications_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.notifications
    ADD CONSTRAINT notifications_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: notifications notifications_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.notifications
    ADD CONSTRAINT notifications_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: oauth_codes oauth_codes_client_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_codes
    ADD CONSTRAINT oauth_codes_client_id_fkey FOREIGN KEY (client_id) REFERENCES legacy.oauth_clients(id) ON DELETE CASCADE;


--
-- Name: oauth_codes oauth_codes_grant_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_codes
    ADD CONSTRAINT oauth_codes_grant_id_fkey FOREIGN KEY (grant_id) REFERENCES legacy.oauth_grants(id) ON DELETE SET NULL;


--
-- Name: oauth_codes oauth_codes_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_codes
    ADD CONSTRAINT oauth_codes_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: oauth_codes oauth_codes_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_codes
    ADD CONSTRAINT oauth_codes_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: oauth_grants oauth_grants_client_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_grants
    ADD CONSTRAINT oauth_grants_client_id_fkey FOREIGN KEY (client_id) REFERENCES legacy.oauth_clients(id) ON DELETE CASCADE;


--
-- Name: oauth_grants oauth_grants_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_grants
    ADD CONSTRAINT oauth_grants_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: oauth_grants oauth_grants_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_grants
    ADD CONSTRAINT oauth_grants_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: oauth_tokens oauth_tokens_grant_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.oauth_tokens
    ADD CONSTRAINT oauth_tokens_grant_id_fkey FOREIGN KEY (grant_id) REFERENCES legacy.oauth_grants(id) ON DELETE CASCADE;


--
-- Name: out_of_office out_of_office_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.out_of_office
    ADD CONSTRAINT out_of_office_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: out_of_office out_of_office_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.out_of_office
    ADD CONSTRAINT out_of_office_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: page_comments page_comments_author_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.page_comments
    ADD CONSTRAINT page_comments_author_id_fkey FOREIGN KEY (author_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: page_comments page_comments_page_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.page_comments
    ADD CONSTRAINT page_comments_page_id_fkey FOREIGN KEY (page_id) REFERENCES legacy.pages(id) ON DELETE CASCADE;


--
-- Name: page_comments page_comments_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.page_comments
    ADD CONSTRAINT page_comments_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: page_versions page_versions_page_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.page_versions
    ADD CONSTRAINT page_versions_page_id_fkey FOREIGN KEY (page_id) REFERENCES legacy.pages(id) ON DELETE CASCADE;


--
-- Name: page_versions page_versions_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.page_versions
    ADD CONSTRAINT page_versions_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: pages pages_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.pages
    ADD CONSTRAINT pages_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: pages pages_parent_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.pages
    ADD CONSTRAINT pages_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES legacy.pages(id) ON DELETE SET NULL;


--
-- Name: pages pages_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.pages
    ADD CONSTRAINT pages_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: pages pages_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.pages
    ADD CONSTRAINT pages_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: project_members project_members_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.project_members
    ADD CONSTRAINT project_members_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: project_members project_members_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.project_members
    ADD CONSTRAINT project_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: project_rules project_rules_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.project_rules
    ADD CONSTRAINT project_rules_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: project_rules project_rules_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.project_rules
    ADD CONSTRAINT project_rules_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: projects projects_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: projects projects_lead_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_lead_id_fkey FOREIGN KEY (lead_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: projects projects_member_template_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_member_template_id_fkey FOREIGN KEY (member_template_id) REFERENCES legacy.templates(id) ON DELETE SET NULL;


--
-- Name: projects projects_public_template_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_public_template_id_fkey FOREIGN KEY (public_template_id) REFERENCES legacy.templates(id) ON DELETE SET NULL;


--
-- Name: projects projects_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.projects
    ADD CONSTRAINT projects_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: properties properties_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.properties
    ADD CONSTRAINT properties_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: properties properties_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.properties
    ADD CONSTRAINT properties_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: push_subscriptions push_subscriptions_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.push_subscriptions
    ADD CONSTRAINT push_subscriptions_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: recurrences recurrences_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.recurrences
    ADD CONSTRAINT recurrences_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: recurrences recurrences_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.recurrences
    ADD CONSTRAINT recurrences_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: recurrences recurrences_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.recurrences
    ADD CONSTRAINT recurrences_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: releases releases_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.releases
    ADD CONSTRAINT releases_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: releases releases_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.releases
    ADD CONSTRAINT releases_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: reminders reminders_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.reminders
    ADD CONSTRAINT reminders_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: reminders reminders_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.reminders
    ADD CONSTRAINT reminders_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: saml_assertions saml_assertions_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.saml_assertions
    ADD CONSTRAINT saml_assertions_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: sessions sessions_impersonator_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sessions
    ADD CONSTRAINT sessions_impersonator_user_id_fkey FOREIGN KEY (impersonator_user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: sessions sessions_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sessions
    ADD CONSTRAINT sessions_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: sla_policies sla_policies_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sla_policies
    ADD CONSTRAINT sla_policies_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: sla_policies sla_policies_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sla_policies
    ADD CONSTRAINT sla_policies_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: sla_settings sla_settings_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sla_settings
    ADD CONSTRAINT sla_settings_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: sla_settings sla_settings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sla_settings
    ADD CONSTRAINT sla_settings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: slack_installs slack_installs_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.slack_installs
    ADD CONSTRAINT slack_installs_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: slack_installs slack_installs_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.slack_installs
    ADD CONSTRAINT slack_installs_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE SET NULL;


--
-- Name: slack_installs slack_installs_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.slack_installs
    ADD CONSTRAINT slack_installs_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: sso_connections sso_connections_updated_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sso_connections
    ADD CONSTRAINT sso_connections_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: sso_connections sso_connections_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.sso_connections
    ADD CONSTRAINT sso_connections_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: state_transitions state_transitions_from_state_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.state_transitions
    ADD CONSTRAINT state_transitions_from_state_id_fkey FOREIGN KEY (from_state_id) REFERENCES legacy.states(id) ON DELETE CASCADE;


--
-- Name: state_transitions state_transitions_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.state_transitions
    ADD CONSTRAINT state_transitions_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: state_transitions state_transitions_to_state_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.state_transitions
    ADD CONSTRAINT state_transitions_to_state_id_fkey FOREIGN KEY (to_state_id) REFERENCES legacy.states(id) ON DELETE CASCADE;


--
-- Name: states states_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.states
    ADD CONSTRAINT states_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: states states_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.states
    ADD CONSTRAINT states_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: subscriptions subscriptions_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.subscriptions
    ADD CONSTRAINT subscriptions_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: teamspace_members teamspace_members_teamspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspace_members
    ADD CONSTRAINT teamspace_members_teamspace_id_fkey FOREIGN KEY (teamspace_id) REFERENCES legacy.teamspaces(id) ON DELETE CASCADE;


--
-- Name: teamspace_members teamspace_members_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspace_members
    ADD CONSTRAINT teamspace_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: teamspace_projects teamspace_projects_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspace_projects
    ADD CONSTRAINT teamspace_projects_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: teamspace_projects teamspace_projects_teamspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspace_projects
    ADD CONSTRAINT teamspace_projects_teamspace_id_fkey FOREIGN KEY (teamspace_id) REFERENCES legacy.teamspaces(id) ON DELETE CASCADE;


--
-- Name: teamspaces teamspaces_lead_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspaces
    ADD CONSTRAINT teamspaces_lead_id_fkey FOREIGN KEY (lead_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: teamspaces teamspaces_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.teamspaces
    ADD CONSTRAINT teamspaces_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: templates templates_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.templates
    ADD CONSTRAINT templates_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: templates templates_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.templates
    ADD CONSTRAINT templates_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: templates templates_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.templates
    ADD CONSTRAINT templates_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: tokens tokens_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.tokens
    ADD CONSTRAINT tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: triage_rotation_members triage_rotation_members_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.triage_rotation_members
    ADD CONSTRAINT triage_rotation_members_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: triage_rotation_members triage_rotation_members_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.triage_rotation_members
    ADD CONSTRAINT triage_rotation_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: triage_settings triage_settings_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.triage_settings
    ADD CONSTRAINT triage_settings_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: triage_settings triage_settings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.triage_settings
    ADD CONSTRAINT triage_settings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: update_comments update_comments_author_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_comments
    ADD CONSTRAINT update_comments_author_id_fkey FOREIGN KEY (author_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: update_comments update_comments_update_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_comments
    ADD CONSTRAINT update_comments_update_id_fkey FOREIGN KEY (update_id) REFERENCES legacy.updates(id) ON DELETE CASCADE;


--
-- Name: update_reactions update_reactions_update_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_reactions
    ADD CONSTRAINT update_reactions_update_id_fkey FOREIGN KEY (update_id) REFERENCES legacy.updates(id) ON DELETE CASCADE;


--
-- Name: update_reactions update_reactions_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_reactions
    ADD CONSTRAINT update_reactions_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: update_reminders update_reminders_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_reminders
    ADD CONSTRAINT update_reminders_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: update_schedules update_schedules_module_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_schedules
    ADD CONSTRAINT update_schedules_module_id_fkey FOREIGN KEY (module_id) REFERENCES legacy.modules(id) ON DELETE CASCADE;


--
-- Name: update_schedules update_schedules_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_schedules
    ADD CONSTRAINT update_schedules_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: update_subscriptions update_subscriptions_initiative_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_subscriptions
    ADD CONSTRAINT update_subscriptions_initiative_id_fkey FOREIGN KEY (initiative_id) REFERENCES legacy.initiatives(id) ON DELETE CASCADE;


--
-- Name: update_subscriptions update_subscriptions_module_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_subscriptions
    ADD CONSTRAINT update_subscriptions_module_id_fkey FOREIGN KEY (module_id) REFERENCES legacy.modules(id) ON DELETE CASCADE;


--
-- Name: update_subscriptions update_subscriptions_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_subscriptions
    ADD CONSTRAINT update_subscriptions_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: update_subscriptions update_subscriptions_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.update_subscriptions
    ADD CONSTRAINT update_subscriptions_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: updates updates_author_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.updates
    ADD CONSTRAINT updates_author_id_fkey FOREIGN KEY (author_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: updates updates_initiative_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.updates
    ADD CONSTRAINT updates_initiative_id_fkey FOREIGN KEY (initiative_id) REFERENCES legacy.initiatives(id) ON DELETE CASCADE;


--
-- Name: updates updates_module_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.updates
    ADD CONSTRAINT updates_module_id_fkey FOREIGN KEY (module_id) REFERENCES legacy.modules(id) ON DELETE CASCADE;


--
-- Name: updates updates_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.updates
    ADD CONSTRAINT updates_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: user_github_accounts user_github_accounts_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.user_github_accounts
    ADD CONSTRAINT user_github_accounts_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: users users_sso_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.users
    ADD CONSTRAINT users_sso_workspace_id_fkey FOREIGN KEY (sso_workspace_id) REFERENCES legacy.workspaces(id) ON DELETE SET NULL;


--
-- Name: view_matches view_matches_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_matches
    ADD CONSTRAINT view_matches_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: view_matches view_matches_view_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_matches
    ADD CONSTRAINT view_matches_view_id_fkey FOREIGN KEY (view_id) REFERENCES legacy.views(id) ON DELETE CASCADE;


--
-- Name: view_matches view_matches_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_matches
    ADD CONSTRAINT view_matches_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: view_subscriptions view_subscriptions_channel_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_subscriptions
    ADD CONSTRAINT view_subscriptions_channel_id_fkey FOREIGN KEY (channel_id) REFERENCES legacy.channels(id) ON DELETE SET NULL;


--
-- Name: view_subscriptions view_subscriptions_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_subscriptions
    ADD CONSTRAINT view_subscriptions_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: view_subscriptions view_subscriptions_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_subscriptions
    ADD CONSTRAINT view_subscriptions_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: view_subscriptions view_subscriptions_view_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_subscriptions
    ADD CONSTRAINT view_subscriptions_view_id_fkey FOREIGN KEY (view_id) REFERENCES legacy.views(id) ON DELETE CASCADE;


--
-- Name: view_subscriptions view_subscriptions_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.view_subscriptions
    ADD CONSTRAINT view_subscriptions_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: views views_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.views
    ADD CONSTRAINT views_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: views views_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.views
    ADD CONSTRAINT views_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: views views_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.views
    ADD CONSTRAINT views_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: webhook_deliveries webhook_deliveries_webhook_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_webhook_id_fkey FOREIGN KEY (webhook_id) REFERENCES legacy.webhooks(id) ON DELETE CASCADE;


--
-- Name: webhooks webhooks_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.webhooks
    ADD CONSTRAINT webhooks_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: webhooks webhooks_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.webhooks
    ADD CONSTRAINT webhooks_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: work_item_aliases work_item_aliases_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_aliases
    ADD CONSTRAINT work_item_aliases_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: work_item_aliases work_item_aliases_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_aliases
    ADD CONSTRAINT work_item_aliases_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_aliases work_item_aliases_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_aliases
    ADD CONSTRAINT work_item_aliases_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: work_item_assignees work_item_assignees_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_assignees
    ADD CONSTRAINT work_item_assignees_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: work_item_assignees work_item_assignees_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_assignees
    ADD CONSTRAINT work_item_assignees_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_drafts work_item_drafts_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_drafts
    ADD CONSTRAINT work_item_drafts_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: work_item_drafts work_item_drafts_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_drafts
    ADD CONSTRAINT work_item_drafts_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: work_item_drafts work_item_drafts_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_drafts
    ADD CONSTRAINT work_item_drafts_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: work_item_labels work_item_labels_label_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_labels
    ADD CONSTRAINT work_item_labels_label_id_fkey FOREIGN KEY (label_id) REFERENCES legacy.labels(id) ON DELETE CASCADE;


--
-- Name: work_item_labels work_item_labels_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_labels
    ADD CONSTRAINT work_item_labels_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_links work_item_links_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_links
    ADD CONSTRAINT work_item_links_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_links work_item_links_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_links
    ADD CONSTRAINT work_item_links_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: work_item_modules work_item_modules_milestone_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_modules
    ADD CONSTRAINT work_item_modules_milestone_id_fkey FOREIGN KEY (milestone_id) REFERENCES legacy.milestones(id) ON DELETE SET NULL;


--
-- Name: work_item_modules work_item_modules_module_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_modules
    ADD CONSTRAINT work_item_modules_module_id_fkey FOREIGN KEY (module_id) REFERENCES legacy.modules(id) ON DELETE CASCADE;


--
-- Name: work_item_modules work_item_modules_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_modules
    ADD CONSTRAINT work_item_modules_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_project_milestones work_item_project_milestones_milestone_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_project_milestones
    ADD CONSTRAINT work_item_project_milestones_milestone_id_fkey FOREIGN KEY (milestone_id) REFERENCES legacy.milestones(id) ON DELETE CASCADE;


--
-- Name: work_item_project_milestones work_item_project_milestones_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_project_milestones
    ADD CONSTRAINT work_item_project_milestones_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_property_values work_item_property_values_property_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_property_values
    ADD CONSTRAINT work_item_property_values_property_id_fkey FOREIGN KEY (property_id) REFERENCES legacy.properties(id) ON DELETE CASCADE;


--
-- Name: work_item_property_values work_item_property_values_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_property_values
    ADD CONSTRAINT work_item_property_values_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_relations work_item_relations_related_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_relations
    ADD CONSTRAINT work_item_relations_related_id_fkey FOREIGN KEY (related_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_relations work_item_relations_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_relations
    ADD CONSTRAINT work_item_relations_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_relations work_item_relations_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_relations
    ADD CONSTRAINT work_item_relations_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: work_item_rule_marks work_item_rule_marks_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_rule_marks
    ADD CONSTRAINT work_item_rule_marks_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_state_history work_item_state_history_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_state_history
    ADD CONSTRAINT work_item_state_history_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_subscriptions work_item_subscriptions_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_subscriptions
    ADD CONSTRAINT work_item_subscriptions_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: work_item_subscriptions work_item_subscriptions_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_subscriptions
    ADD CONSTRAINT work_item_subscriptions_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: work_item_types work_item_types_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_types
    ADD CONSTRAINT work_item_types_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: work_item_types work_item_types_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_item_types
    ADD CONSTRAINT work_item_types_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: work_items work_items_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: work_items work_items_cycle_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_cycle_id_fkey FOREIGN KEY (cycle_id) REFERENCES legacy.cycles(id) ON DELETE SET NULL;


--
-- Name: work_items work_items_delegate_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_delegate_id_fkey FOREIGN KEY (delegate_id) REFERENCES legacy.agents(id) ON DELETE SET NULL;


--
-- Name: work_items work_items_delegated_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_delegated_by_fkey FOREIGN KEY (delegated_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: work_items work_items_parent_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES legacy.work_items(id) ON DELETE SET NULL;


--
-- Name: work_items work_items_project_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_project_id_fkey FOREIGN KEY (project_id) REFERENCES legacy.projects(id) ON DELETE CASCADE;


--
-- Name: work_items work_items_project_workspace_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_project_workspace_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES legacy.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: work_items work_items_release_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_release_id_fkey FOREIGN KEY (release_id) REFERENCES legacy.releases(id) ON DELETE SET NULL;


--
-- Name: work_items work_items_sla_policy_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_sla_policy_id_fkey FOREIGN KEY (sla_policy_id) REFERENCES legacy.sla_policies(id) ON DELETE SET NULL;


--
-- Name: work_items work_items_state_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_state_id_fkey FOREIGN KEY (state_id) REFERENCES legacy.states(id);


--
-- Name: work_items work_items_type_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_type_id_fkey FOREIGN KEY (type_id) REFERENCES legacy.work_item_types(id) ON DELETE SET NULL;


--
-- Name: work_items work_items_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.work_items
    ADD CONSTRAINT work_items_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: worklogs worklogs_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.worklogs
    ADD CONSTRAINT worklogs_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: worklogs worklogs_work_item_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.worklogs
    ADD CONSTRAINT worklogs_work_item_id_fkey FOREIGN KEY (work_item_id) REFERENCES legacy.work_items(id) ON DELETE CASCADE;


--
-- Name: worklogs worklogs_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.worklogs
    ADD CONSTRAINT worklogs_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_audit_events workspace_audit_events_actor_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_audit_events
    ADD CONSTRAINT workspace_audit_events_actor_user_id_fkey FOREIGN KEY (actor_user_id) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: workspace_audit_events workspace_audit_events_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_audit_events
    ADD CONSTRAINT workspace_audit_events_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_funding workspace_funding_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_funding
    ADD CONSTRAINT workspace_funding_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_invitations workspace_invitations_invited_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_invitations
    ADD CONSTRAINT workspace_invitations_invited_by_fkey FOREIGN KEY (invited_by) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: workspace_invitations workspace_invitations_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_invitations
    ADD CONSTRAINT workspace_invitations_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_members workspace_members_user_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_members
    ADD CONSTRAINT workspace_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES legacy.users(id) ON DELETE CASCADE;


--
-- Name: workspace_members workspace_members_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_members
    ADD CONSTRAINT workspace_members_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_tracker_settings workspace_tracker_settings_updated_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_tracker_settings
    ADD CONSTRAINT workspace_tracker_settings_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- Name: workspace_tracker_settings workspace_tracker_settings_workspace_id_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspace_tracker_settings
    ADD CONSTRAINT workspace_tracker_settings_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES legacy.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspaces workspaces_created_by_fkey; Type: FK CONSTRAINT; Schema: legacy; Owner: -
--

ALTER TABLE ONLY legacy.workspaces
    ADD CONSTRAINT workspaces_created_by_fkey FOREIGN KEY (created_by) REFERENCES legacy.users(id) ON DELETE SET NULL;


--
-- PostgreSQL database dump complete
--


