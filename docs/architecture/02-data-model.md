# 02 — Logical data model

PostgreSQL is the source of truth. Everything in Redis and NATS can be rebuilt
or re-derived from these tables. The SQL below is the *logical* model: the
real migrations (M1+) follow it, and any difference is a doc change in the same
PR.

Conventions:

- `bigint GENERATED ALWAYS AS IDENTITY` primary keys for entities; `uuid`
  (`uuidv7()`, built into Postgres 18) for event and message IDs.
- `timestamptz` everywhere, set from the database clock (`now()`).
- Enum-like columns are `text` with a `CHECK` constraint, not Postgres `ENUM`
  types. Adding a value is then a one-line constraint change instead of an
  `ALTER TYPE` that can't run inside a transaction on older versions and is
  awkward to roll back.
- Provider keys are `text` validated in code by the provider registry, not a
  foreign key to a `providers` table. Providers are code. A table would
  duplicate the registry and drift from it.
- `jsonb` only for genuinely provider-shaped data (locators, cursors, raw
  payloads, evidence). Anything we filter or join on gets a real column.

## Entity-relationship diagram

```mermaid
erDiagram
    companies ||--o{ company_aliases : "known as"
    companies ||--o{ discovery_targets : "investigated via"
    companies ||--o{ sources : "publishes through"
    companies ||--o{ jobs : "hires for"
    discovery_targets ||--o{ discovery_candidates : "yields"
    discovery_candidates |o--o| sources : "promoted to"
    sources ||--o{ fetch_runs : "collected by"
    sources ||--o{ source_postings : "lists"
    sources |o--o| fetch_runs : "active_run_id"
    jobs ||--o{ source_postings : "canonical for"

    companies {
        bigint id PK
        text name
        text primary_domain UK
    }
    company_aliases {
        bigint company_id FK
        text kind
        text value
    }
    discovery_targets {
        bigint id PK
        bigint company_id FK
        text domain UK
        text state
        bigint lease_token
    }
    discovery_candidates {
        bigint id PK
        bigint target_id FK
        text provider
        text locator_key
        text state
        bigint source_id FK
    }
    sources {
        bigint id PK
        bigint company_id FK
        text provider
        text locator_key
        text kind
        text mode
        text status
        timestamptz next_fetch_at
        bigint active_run_id
    }
    fetch_runs {
        bigint id PK
        bigint source_id FK
        text state
        bigint lease_token
        timestamptz lease_expires_at
    }
    source_postings {
        bigint id PK
        bigint source_id FK
        text external_id
        bigint job_id FK
        text status
        bigint version
    }
    jobs {
        bigint id PK
        bigint company_id FK
        text fingerprint UK
        text status
    }
    outbox {
        uuid id PK
        text subject
        timestamptz published_at
    }
    processed_messages {
        text consumer PK
        uuid message_id PK
    }
    dead_letters {
        bigint id PK
        text consumer
        uuid message_id
    }
```

## Tables

### companies, company_aliases

```sql
CREATE TABLE companies (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name            text NOT NULL CHECK (name <> ''),
  primary_domain  text UNIQUE CHECK (primary_domain = lower(primary_domain)),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

-- Extra names and domains used by the resolver and by discovery dedupe.
CREATE TABLE company_aliases (
  company_id  bigint NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
  kind        text   NOT NULL CHECK (kind IN ('domain', 'name')),
  value       text   NOT NULL,            -- domain: lower-case, no "www."; name: normalized
  PRIMARY KEY (kind, value)               -- one alias points at one company
);
CREATE INDEX ON company_aliases (company_id);
```

`primary_domain` is nullable: aggregator results often name a company we can't
tie to a domain yet.

### discovery_targets

A company/domain we want to find job sources for.

```sql
CREATE TABLE discovery_targets (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  company_id       bigint REFERENCES companies(id),
  domain           text NOT NULL UNIQUE CHECK (domain = lower(domain)),
  origin           text NOT NULL,          -- seed list / import name, for provenance
  state            text NOT NULL DEFAULT 'pending'
                   CHECK (state IN ('pending','queued','detecting','detected',
                                    'no_sources','failed','blocked')),
  attempts         int  NOT NULL DEFAULT 0,
  next_attempt_at  timestamptz NOT NULL DEFAULT now(),
  lease_owner      text,
  lease_token      bigint NOT NULL DEFAULT 0,
  lease_expires_at timestamptz,
  last_error       text,
  detected_at      timestamptz,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX discovery_targets_due ON discovery_targets (next_attempt_at)
  WHERE state IN ('pending','failed');
CREATE INDEX discovery_targets_expired_leases ON discovery_targets (lease_expires_at)
  WHERE state = 'detecting';
```

```mermaid
stateDiagram-v2
    [*] --> pending: seed imported
    pending --> queued: coordinator emits detect task
    queued --> detecting: worker claims lease
    detecting --> detected: ≥1 candidate found
    detecting --> no_sources: nothing found
    detecting --> failed: transient error (retry with backoff)
    detecting --> blocked: 401/403/challenge or robots disallow
    detecting --> queued: lease expired (reaper)
    failed --> queued: next_attempt_at reached, attempts < max
    detected --> queued: periodic re-detection (e.g. 90 days)
    no_sources --> queued: periodic re-detection
```

### discovery_candidates

A hypothesis: "this target probably publishes jobs at provider P, locator L".

```sql
CREATE TABLE discovery_candidates (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  target_id        bigint NOT NULL REFERENCES discovery_targets(id) ON DELETE CASCADE,
  provider         text   NOT NULL,
  locator          jsonb  NOT NULL,
  locator_key      text   NOT NULL,
  detector         text   NOT NULL,        -- which detector produced it
  confidence       smallint NOT NULL CHECK (confidence BETWEEN 0 AND 100),
  evidence         jsonb  NOT NULL,        -- where/how it was found (URL, snippet, rule)
  state            text   NOT NULL DEFAULT 'detected'
                   CHECK (state IN ('detected','validating','valid','invalid',
                                    'needs_review','promoted','rejected','error')),
  validation       jsonb,                  -- validator output: job count, board name, match reason
  attempts         int    NOT NULL DEFAULT 0,
  next_attempt_at  timestamptz,
  lease_owner      text,
  lease_token      bigint NOT NULL DEFAULT 0,
  lease_expires_at timestamptz,
  source_id        bigint REFERENCES sources(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (target_id, provider, locator_key),
  CHECK ((state = 'promoted') = (source_id IS NOT NULL))
);
CREATE INDEX ON discovery_candidates (provider, locator_key);
CREATE INDEX discovery_candidates_retry ON discovery_candidates (next_attempt_at)
  WHERE state = 'error';
```

Uniqueness is per target, not global: `acme.com` and `acme.io` may both point
at `greenhouse:acme`. Global uniqueness lives on `sources`, so promotion of the
second candidate is an `ON CONFLICT DO NOTHING` that links to the existing source.

```mermaid
stateDiagram-v2
    [*] --> detected
    detected --> validating: coordinator requests validation
    validating --> valid: probe OK and evidence matches target
    validating --> invalid: 404 / empty / belongs to another company
    validating --> needs_review: probe OK but evidence is weak
    validating --> error: transient failure (retry)
    error --> validating: retry
    validating --> detected: lease expired (reaper)
    valid --> promoted: policy allows → source created/linked
    needs_review --> promoted: operator approves
    needs_review --> rejected: operator rejects
    valid --> rejected: policy forbids (e.g. provider not allowed)
```

### sources

One place we collect from. The central table of the system.

```sql
CREATE TABLE sources (
  id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  company_id            bigint REFERENCES companies(id),   -- NULL for aggregator searches
  provider              text   NOT NULL,
  kind                  text   NOT NULL CHECK (kind IN ('ats_board','careers_site','feed','aggregator_api')),
  mode                  text   NOT NULL CHECK (mode IN ('snapshot','incremental','search')),
  locator               jsonb  NOT NULL,
  locator_key           text   NOT NULL,
  origin                text   NOT NULL CHECK (origin IN ('discovery','manual','import')),
  candidate_id          bigint,                             -- provenance, no FK (cycle)
  status                text   NOT NULL DEFAULT 'active'
                        CHECK (status IN ('active','failing','paused','blocked','needs_review','retired')),
  status_reason         text,
  fetch_interval        interval NOT NULL CHECK (fetch_interval >= interval '1 minute'),
  next_fetch_at         timestamptz NOT NULL DEFAULT now(),
  active_run_id         bigint,                             -- the "one run at a time" mutex
  consecutive_failures  int NOT NULL DEFAULT 0,
  last_attempt_at       timestamptz,
  last_success_at       timestamptz,
  cursor                jsonb,                              -- incremental position, advanced only on commit
  http_etag             text,
  http_last_modified    text,
  open_postings         int NOT NULL DEFAULT 0,             -- denormalized, for guards and dashboards
  settings              jsonb NOT NULL DEFAULT '{}',        -- per-source overrides (interval, limits)
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (provider, locator_key)
);
CREATE INDEX sources_due ON sources (next_fetch_at)
  WHERE status IN ('active','failing') AND active_run_id IS NULL;
CREATE INDEX ON sources (company_id);
```

```mermaid
stateDiagram-v2
    [*] --> active: promoted / imported
    active --> failing: run failed (consecutive_failures ≥ 1)
    failing --> active: run succeeded
    failing --> retired: not_found N times (board deleted)
    failing --> paused: failures ≥ max → human looks
    active --> blocked: 401/403/challenge/policy
    failing --> blocked: 401/403/challenge/policy
    active --> needs_review: mass-close guard tripped
    needs_review --> active: operator confirms
    paused --> active: operator resumes
    blocked --> active: operator resolves (e.g. got API access)
    active --> retired: operator / company gone
```

**Why `active_run_id` instead of a partial unique index on `fetch_runs`?**
A partial unique index `ON fetch_runs (source_id) WHERE state IN ('scheduled','running')`
also enforces "one active run per source", but `fetch_runs` is the
fastest-growing table and will be partitioned by time (M10). Unique indexes on a
partitioned table must include the partition key, so a global "one active
run" index would stop working. Putting the mutex on the `sources` row keeps the
rule enforceable forever, and the scheduler's claim already locks that row.

### fetch_runs

One attempt to collect one source. High volume (≈ 1–3M rows/day at 50k
sources), so it's append-mostly, partitioned by `scheduled_at` in M10 and kept
for 14–30 days. Nothing else holds a foreign key to it for that reason.

```sql
CREATE TABLE fetch_runs (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  source_id        bigint NOT NULL REFERENCES sources(id),
  trigger          text   NOT NULL CHECK (trigger IN ('schedule','manual','retry')),
  state            text   NOT NULL DEFAULT 'scheduled'
                   CHECK (state IN ('scheduled','running','succeeded','failed','abandoned')),
  scheduled_at     timestamptz NOT NULL DEFAULT now(),
  started_at       timestamptz,
  finished_at      timestamptz,
  claims           int    NOT NULL DEFAULT 0,      -- how many times a worker claimed it
  lease_owner      text,
  lease_token      bigint NOT NULL DEFAULT 0,      -- fencing token, +1 on every claim
  lease_expires_at timestamptz,
  complete         boolean,                        -- every page fetched and sane
  not_modified     boolean NOT NULL DEFAULT false, -- 304 / unchanged ETag
  pages            int NOT NULL DEFAULT 0,
  requests         int NOT NULL DEFAULT 0,         -- also the source of truth for quota usage
  items_seen       int NOT NULL DEFAULT 0,
  items_created    int NOT NULL DEFAULT 0,
  items_updated    int NOT NULL DEFAULT 0,
  items_reopened   int NOT NULL DEFAULT 0,
  items_closed     int NOT NULL DEFAULT 0,
  http_status      int,
  error_class      text CHECK (error_class IN ('transient','rate_limited','blocked','not_found',
                                               'parse','policy','suspect_result','internal')),
  error_message    text,
  cursor_before    jsonb,
  cursor_after     jsonb,
  CHECK (state NOT IN ('succeeded','failed','abandoned') OR finished_at IS NOT NULL)
);
CREATE INDEX ON fetch_runs (source_id, id DESC);
CREATE INDEX fetch_runs_expired ON fetch_runs (lease_expires_at) WHERE state = 'running';
CREATE INDEX fetch_runs_stuck   ON fetch_runs (scheduled_at)     WHERE state = 'scheduled';
```

```mermaid
stateDiagram-v2
    [*] --> scheduled: scheduler claims source (TX with outbox)
    scheduled --> running: fetcher claims (lease_token+1)
    running --> running: lease extended (heartbeat)
    running --> succeeded: finalize TX (token matches)
    running --> failed: error classified (token matches)
    running --> running: lease expired → another worker reclaims (token+1)
    running --> abandoned: lease expired and redeliveries exhausted (reaper)
    scheduled --> abandoned: never claimed after re-emits (reaper)
    succeeded --> [*]
    failed --> [*]
    abandoned --> [*]
```

Every transition to a terminal state also clears `sources.active_run_id` (if it
still equals this run) in the same transaction.

### source_postings

A posting **as one source sees it**. Identity: `(source_id, external_id)`.

```sql
CREATE TABLE source_postings (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  source_id          bigint NOT NULL REFERENCES sources(id),
  external_id        text   NOT NULL,               -- provider's ID, always stored as text
  job_id             bigint REFERENCES jobs(id),    -- set by the resolver (M8)
  status             text   NOT NULL DEFAULT 'open' CHECK (status IN ('open','closed')),
  close_reason       text CHECK (close_reason IN ('missing_from_snapshot','explicit',
                                                  'expired','ttl','source_retired')),
  -- normalized fields (see 03-contracts: posting.Posting)
  title              text NOT NULL,
  company_name       text,
  locations          jsonb NOT NULL DEFAULT '[]',
  workplace_type     text CHECK (workplace_type IN ('onsite','hybrid','remote','unknown')),
  employment_type    text,
  department         text,
  url                text NOT NULL,
  apply_url          text,
  description        text,                          -- NULL when policy forbids storing it
  description_format text CHECK (description_format IN ('html','text')),
  compensation       jsonb,
  posted_at          timestamptz,
  source_updated_at  timestamptz,
  valid_through      timestamptz,
  attribution        jsonb,                          -- required credit/link-back for this posting
  raw                jsonb,                          -- provider payload, if retention allows
  content_hash       bytea NOT NULL,                 -- sha256 of normalized fields
  version            bigint NOT NULL DEFAULT 1,      -- +1 on every change; carried in events
  missing_runs       smallint NOT NULL DEFAULT 0,    -- consecutive complete snapshots without it
  first_seen_run_id  bigint NOT NULL,
  first_seen_at      timestamptz NOT NULL DEFAULT now(),
  last_seen_at       timestamptz NOT NULL DEFAULT now(),
  last_changed_at    timestamptz NOT NULL DEFAULT now(),
  closed_at          timestamptz,
  retain_until       timestamptz,                    -- hard delete after this (provider policy)
  UNIQUE (source_id, external_id),
  CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);
CREATE INDEX source_postings_open      ON source_postings (source_id) WHERE status = 'open';
CREATE INDEX source_postings_job       ON source_postings (job_id) WHERE job_id IS NOT NULL;
CREATE INDEX source_postings_unresolved ON source_postings (id) WHERE job_id IS NULL;
CREATE INDEX source_postings_retention ON source_postings (retain_until) WHERE retain_until IS NOT NULL;
CREATE INDEX source_postings_url       ON source_postings (url);  -- resolver: aggregator URL → ATS posting
```

```mermaid
stateDiagram-v2
    [*] --> open: first seen (posting.created)
    open --> open: content_hash changed (posting.updated, version+1)
    open --> closed: snapshot: missing in ≥2 consecutive complete runs
    open --> closed: incremental: explicit delete / valid_through passed / TTL
    open --> closed: search: valid_through passed / TTL
    closed --> open: seen again (posting.reopened, version+1)
    closed --> [*]: retain_until passed → hard delete
```

**Write amplification decision.** A naive design updates `last_seen_at` on
every posting on every run: at 3M open postings fetched hourly that's ~850 row
updates/s of pure churn, and every update leaves a dead tuple for VACUUM. We
avoid it:

- The upsert only writes when something changed:
  `ON CONFLICT (source_id, external_id) DO UPDATE ... WHERE source_postings.content_hash IS DISTINCT FROM EXCLUDED.content_hash OR source_postings.status = 'closed' OR source_postings.missing_runs > 0`.
- For **snapshot** sources the fetcher keeps the set of `external_id`s it saw
  (≤ ~10k short strings) and hands it to the finalize step, which closes
  "open postings of this source whose external_id isn't in the set". "Last seen"
  for an open snapshot posting is then simply the source's `last_success_at`.
- For **incremental/search** sources, results are small and bounded, so
  updating `last_seen_at` for the returned rows is fine. TTL expiry needs it.

### jobs

The canonical job across sources. Populated by the resolver (M8).

```sql
CREATE TABLE jobs (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  company_id         bigint REFERENCES companies(id),
  fingerprint        text   NOT NULL UNIQUE,
  title              text   NOT NULL,
  normalized_title   text   NOT NULL,
  location_key       text   NOT NULL,          -- normalized primary location or 'remote:<region>'
  status             text   NOT NULL CHECK (status IN ('open','closed')),
  primary_posting_id bigint,                   -- best source (ATS beats aggregator)
  posting_count      int    NOT NULL DEFAULT 0,
  version            bigint NOT NULL DEFAULT 1,
  first_seen_at      timestamptz NOT NULL,
  last_seen_at       timestamptz NOT NULL,
  closed_at          timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON jobs (company_id, status);
```

#### Canonical identity

Two identities, on purpose:

| | Source posting | Job |
|-|----------------|-----|
| Key | `(source_id, external_id)` — exact, given by the provider | `fingerprint` — inferred |
| Stable? | Yes, as long as the provider keeps its IDs | Can change if our rules improve |
| Who sets it | fetcher | resolver |

Keeping them separate means a wrong merge (two different jobs treated as one)
is a cheap fix: change the resolver rule, re-run it, and source postings are
never touched or refetched.

Resolver order, strongest signal first:

1. **URL link.** An aggregator posting whose `url`/`apply_url` canonicalizes to
   a known ATS posting URL joins that posting's job.
2. **Fingerprint within a company.**
   `sha256(company_id ‖ normalized_title ‖ location_key)`.
3. **Otherwise** a new job.

Known trade-off: two genuinely separate openings with the same title and
location at the same company merge into one job. That's acceptable (and often
correct: one req, many seats), and the source postings still keep both.

A job is `open` when any of its source postings is open. Precedence for the
primary posting: ATS board > company site > feed > aggregator.

### outbox

```sql
CREATE TABLE outbox (
  id                uuid PRIMARY KEY DEFAULT uuidv7(),   -- also the Nats-Msg-Id
  subject           text  NOT NULL,                      -- full NATS subject
  event_type        text  NOT NULL,                      -- e.g. 'posting.created'
  aggregate_type    text  NOT NULL,                      -- 'source_posting', 'fetch_run', ...
  aggregate_id      text  NOT NULL,
  aggregate_version bigint,
  payload           jsonb NOT NULL,
  headers           jsonb NOT NULL DEFAULT '{}',         -- traceparent, schema version
  created_at        timestamptz NOT NULL DEFAULT now(),
  published_at      timestamptz,
  publish_attempts  int NOT NULL DEFAULT 0,
  next_attempt_at   timestamptz NOT NULL DEFAULT now(),  -- backoff after a failed publish
  last_error        text
);
CREATE INDEX outbox_unpublished ON outbox (next_attempt_at) WHERE published_at IS NULL;
CREATE INDEX outbox_published   ON outbox (published_at) WHERE published_at IS NOT NULL; -- cleanup
```

Published rows are deleted in batches after 3 days (or the table is
partitioned by day and old partitions are dropped, if delete churn hurts).

### processed_messages (inbox)

```sql
CREATE TABLE processed_messages (
  consumer     text NOT NULL,
  message_id   uuid NOT NULL,
  processed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (consumer, message_id)
);
CREATE INDEX ON processed_messages (processed_at);   -- cleanup after 14 days
```

Used by consumers whose side effects aren't naturally idempotent. Insert
happens **in the same transaction** as the side effect; a conflict means
"already done → ack". Retention must exceed the longest possible redelivery
window (stream max age + max backoff), so 14 days vs a 7-day event stream.

### dead_letters

```sql
CREATE TABLE dead_letters (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  stream       text NOT NULL,
  consumer     text NOT NULL,
  subject      text NOT NULL,
  message_id   uuid,
  stream_seq   bigint NOT NULL,
  deliveries   int  NOT NULL,
  headers      jsonb NOT NULL,
  payload      bytea NOT NULL,
  error        text NOT NULL,
  failed_at    timestamptz NOT NULL DEFAULT now(),
  replayed_at  timestamptz,
  UNIQUE (consumer, stream_seq)
);
```

Dead letters live in Postgres (queryable, joinable with runs and sources,
backed up) rather than only in a NATS DLQ stream. `jobradar dlq replay`
re-publishes selected rows.

## Key queries (shape, not final sqlc)

**Scheduler claim** — one transaction, also inserts one outbox row per run:

```sql
WITH due AS (
  SELECT id FROM sources
  WHERE status IN ('active','failing') AND active_run_id IS NULL AND next_fetch_at <= now()
  ORDER BY next_fetch_at
  LIMIT $1
  FOR UPDATE SKIP LOCKED
), runs AS (
  INSERT INTO fetch_runs (source_id, trigger)
  SELECT id, 'schedule' FROM due
  RETURNING id, source_id
)
UPDATE sources s
SET active_run_id = r.id,
    next_fetch_at = now() + s.fetch_interval * (0.9 + random() * 0.2),  -- ±10% jitter
    updated_at    = now()
FROM runs r
WHERE s.id = r.source_id
RETURNING s.id, s.provider, r.id AS run_id;
```

**Fetcher claim** (fencing token issued here):

```sql
UPDATE fetch_runs
SET state = 'running', claims = claims + 1, lease_token = lease_token + 1,
    lease_owner = $worker, lease_expires_at = now() + $ttl,
    started_at = coalesce(started_at, now())
WHERE id = $run_id
  AND (state = 'scheduled' OR (state = 'running' AND lease_expires_at < now()))
RETURNING lease_token, source_id;
```

**Fence check** — first statement of every page/finalize transaction:

```sql
SELECT 1 FROM fetch_runs
WHERE id = $run_id AND state = 'running' AND lease_token = $token
FOR UPDATE;            -- no row → we lost the lease → ROLLBACK
```

`FOR UPDATE` makes a concurrent reclaim wait for our commit (or us wait for
theirs), so "check then write" can't interleave with a takeover.

**Snapshot close** (finalize, only when `complete` and guards pass):

```sql
UPDATE source_postings
SET missing_runs = missing_runs + 1,
    status    = CASE WHEN missing_runs + 1 >= $hysteresis THEN 'closed' ELSE status END,
    closed_at = CASE WHEN missing_runs + 1 >= $hysteresis THEN now() END,
    close_reason = CASE WHEN missing_runs + 1 >= $hysteresis THEN 'missing_from_snapshot' END,
    version   = version + CASE WHEN missing_runs + 1 >= $hysteresis THEN 1 ELSE 0 END
WHERE source_id = $source_id AND status = 'open'
  AND NOT (external_id = ANY($seen_ids))
RETURNING id, external_id, status, version;   -- closed rows → posting.closed outbox events
```

## Index summary

| Index | Serves | Why partial |
|-------|--------|-------------|
| `sources_due` | scheduler claim | Only schedulable rows; stays small and hot |
| `fetch_runs_expired`, `fetch_runs_stuck` | reaper | Only a handful of rows are ever running/scheduled |
| `source_postings_open` | snapshot close, open counts | Closed postings accumulate forever |
| `source_postings_unresolved` | resolver backfill | Shrinks to ~0 in steady state |
| `outbox_unpublished` | relay polling | Normally near-empty; must stay tiny |
| `discovery_*_due/retry` | coordinator | Only rows that need action |

## Retention

| Data | Kept for | Mechanism |
|------|----------|-----------|
| `fetch_runs` | 30 days | weekly partitions, drop old (M10); delete batches before then |
| `outbox` (published) | 3 days | batched delete |
| `processed_messages` | 14 days | batched delete |
| `source_postings.raw` | per provider policy (default 30 days) | set to NULL by retention job |
| `source_postings` from restricted providers | `retain_until` from policy | hard delete by retention job; emits `posting.purged` |
| `dead_letters` | until resolved + 30 days | manual / job |
