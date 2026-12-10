-- 000001_init: core ingestion schema (M1).
-- Logical model and rationale: docs/architecture/02-data-model.md.
-- Discovery tables arrive in M7, jobs (and source_postings.job_id) in M8.
-- Requires PostgreSQL 18+ for the built-in uuidv7().

CREATE TABLE companies (
  id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name           text NOT NULL CHECK (name <> ''),
  primary_domain text UNIQUE CHECK (primary_domain = lower(primary_domain)),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);

-- Extra names and domains for a company. One alias points at one company.
CREATE TABLE company_aliases (
  company_id bigint NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
  kind       text   NOT NULL CHECK (kind IN ('domain', 'name')),
  value      text   NOT NULL CHECK (value <> ''),
  PRIMARY KEY (kind, value)
);
CREATE INDEX company_aliases_company_id ON company_aliases (company_id);

-- One place we collect jobs from: provider + locator.
CREATE TABLE sources (
  id                   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  company_id           bigint REFERENCES companies (id),
  provider             text   NOT NULL CHECK (provider <> ''),
  kind                 text   NOT NULL CHECK (kind IN ('ats_board', 'careers_site', 'feed', 'aggregator_api')),
  mode                 text   NOT NULL CHECK (mode IN ('snapshot', 'incremental', 'search')),
  locator              jsonb  NOT NULL,
  locator_key          text   NOT NULL CHECK (locator_key <> ''),
  origin               text   NOT NULL CHECK (origin IN ('discovery', 'manual', 'import')),
  candidate_id         bigint, -- provenance; FK added with discovery_candidates in M7
  status               text   NOT NULL DEFAULT 'active'
                       CHECK (status IN ('active', 'failing', 'paused', 'blocked', 'needs_review', 'retired')),
  status_reason        text,
  fetch_interval       interval NOT NULL CHECK (fetch_interval >= interval '1 minute'),
  next_fetch_at        timestamptz NOT NULL DEFAULT now(),
  active_run_id        bigint, -- "one run at a time" mutex; see 02-data-model.md
  consecutive_failures int NOT NULL DEFAULT 0 CHECK (consecutive_failures >= 0),
  last_attempt_at      timestamptz,
  last_success_at      timestamptz,
  cursor               jsonb,
  http_etag            text,
  http_last_modified   text,
  open_postings        int NOT NULL DEFAULT 0 CHECK (open_postings >= 0),
  settings             jsonb NOT NULL DEFAULT '{}',
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, locator_key)
);
CREATE INDEX sources_due ON sources (next_fetch_at)
  WHERE status IN ('active', 'failing') AND active_run_id IS NULL;
CREATE INDEX sources_company_id ON sources (company_id);

-- One attempt to collect one source. No other table references it, so it can
-- be partitioned by time later (M10).
CREATE TABLE fetch_runs (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  source_id        bigint NOT NULL REFERENCES sources (id),
  trigger          text   NOT NULL CHECK (trigger IN ('schedule', 'manual', 'retry')),
  state            text   NOT NULL DEFAULT 'scheduled'
                   CHECK (state IN ('scheduled', 'running', 'succeeded', 'failed', 'abandoned')),
  scheduled_at     timestamptz NOT NULL DEFAULT now(),
  started_at       timestamptz,
  finished_at      timestamptz,
  claims           int    NOT NULL DEFAULT 0,
  lease_owner      text,
  lease_token      bigint NOT NULL DEFAULT 0,
  lease_expires_at timestamptz,
  complete         boolean,
  not_modified     boolean NOT NULL DEFAULT false,
  pages            int NOT NULL DEFAULT 0,
  requests         int NOT NULL DEFAULT 0,
  items_seen       int NOT NULL DEFAULT 0,
  items_created    int NOT NULL DEFAULT 0,
  items_updated    int NOT NULL DEFAULT 0,
  items_reopened   int NOT NULL DEFAULT 0,
  items_closed     int NOT NULL DEFAULT 0,
  http_status      int,
  error_class      text CHECK (error_class IN ('transient', 'rate_limited', 'blocked', 'not_found',
                                               'parse', 'policy', 'suspect_result', 'internal')),
  error_message    text,
  cursor_before    jsonb,
  cursor_after     jsonb,
  CHECK (state NOT IN ('succeeded', 'failed', 'abandoned') OR finished_at IS NOT NULL)
);
CREATE INDEX fetch_runs_source_id ON fetch_runs (source_id, id DESC);
CREATE INDEX fetch_runs_expired ON fetch_runs (lease_expires_at) WHERE state = 'running';
CREATE INDEX fetch_runs_stuck ON fetch_runs (scheduled_at) WHERE state = 'scheduled';

-- A posting as one source sees it. Identity: (source_id, external_id).
CREATE TABLE source_postings (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  source_id          bigint NOT NULL REFERENCES sources (id),
  external_id        text   NOT NULL CHECK (external_id <> ''),
  status             text   NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
  close_reason       text CHECK (close_reason IN ('missing_from_snapshot', 'explicit',
                                                  'expired', 'ttl', 'source_retired')),
  title              text NOT NULL,
  company_name       text,
  locations          jsonb NOT NULL DEFAULT '[]',
  workplace_type     text CHECK (workplace_type IN ('onsite', 'hybrid', 'remote', 'unknown')),
  employment_type    text,
  department         text,
  url                text NOT NULL,
  apply_url          text,
  description        text,
  description_format text CHECK (description_format IN ('html', 'text')),
  compensation       jsonb,
  posted_at          timestamptz,
  source_updated_at  timestamptz,
  valid_through      timestamptz,
  attribution        jsonb,
  raw                jsonb,
  content_hash       bytea NOT NULL CHECK (length(content_hash) = 32),
  version            bigint NOT NULL DEFAULT 1,
  missing_runs       smallint NOT NULL DEFAULT 0,
  first_seen_run_id  bigint NOT NULL, -- no FK: fetch_runs gets partitioned and pruned
  first_seen_at      timestamptz NOT NULL DEFAULT now(),
  last_seen_at       timestamptz NOT NULL DEFAULT now(),
  last_changed_at    timestamptz NOT NULL DEFAULT now(),
  closed_at          timestamptz,
  retain_until       timestamptz,
  UNIQUE (source_id, external_id),
  CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);
CREATE INDEX source_postings_open ON source_postings (source_id) WHERE status = 'open';
CREATE INDEX source_postings_retention ON source_postings (retain_until) WHERE retain_until IS NOT NULL;
CREATE INDEX source_postings_url ON source_postings (url);

-- Events and tasks waiting to be published to NATS by the outbox relay.
CREATE TABLE outbox (
  id                uuid PRIMARY KEY DEFAULT uuidv7(), -- also the Nats-Msg-Id
  subject           text  NOT NULL,
  event_type        text  NOT NULL,
  aggregate_type    text  NOT NULL,
  aggregate_id      text  NOT NULL,
  aggregate_version bigint,
  payload           jsonb NOT NULL,
  headers           jsonb NOT NULL DEFAULT '{}',
  created_at        timestamptz NOT NULL DEFAULT now(),
  published_at      timestamptz,
  publish_attempts  int NOT NULL DEFAULT 0,
  next_attempt_at   timestamptz NOT NULL DEFAULT now(),
  last_error        text
);
CREATE INDEX outbox_unpublished ON outbox (next_attempt_at) WHERE published_at IS NULL;
CREATE INDEX outbox_published ON outbox (published_at) WHERE published_at IS NOT NULL;

-- Inbox for consumers whose side effects aren't naturally idempotent.
CREATE TABLE processed_messages (
  consumer     text NOT NULL,
  message_id   uuid NOT NULL,
  processed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (consumer, message_id)
);
CREATE INDEX processed_messages_processed_at ON processed_messages (processed_at);

-- Messages that failed every delivery attempt.
CREATE TABLE dead_letters (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  stream      text NOT NULL,
  consumer    text NOT NULL,
  subject     text NOT NULL,
  message_id  uuid,
  stream_seq  bigint NOT NULL,
  deliveries  int  NOT NULL,
  headers     jsonb NOT NULL,
  payload     bytea NOT NULL,
  error       text NOT NULL,
  failed_at   timestamptz NOT NULL DEFAULT now(),
  replayed_at timestamptz,
  UNIQUE (consumer, stream_seq)
);
