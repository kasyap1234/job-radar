# 01 — System overview

job-radar finds the places where companies publish jobs (**discovery**), keeps a
durable list of those places (**sources**), and periodically collects their
postings (**ingestion**). It's built to grow from 30 hand-picked boards to
tens of thousands of sources across many ATS providers, careers websites,
feeds and authorized aggregator APIs.

Product features such as alerts, matching and a public API sit *downstream* of
ingestion. They consume its events and aren't part of this design (see
milestone M11).

## Goals and non-goals

**Goals**

- Source-agnostic: an ATS board, a careers page with JSON-LD, an RSS feed and a
  search API are all just `sources` with a provider, a locator and a
  collection mode.
- Correct lifecycle: know when a posting opened, changed and closed, using the
  semantics each source type supports (and nothing more).
- Durable and restartable: `kill -9` on any process loses nothing and doesn't
  corrupt state. Duplicates are absorbed, not prevented by hope.
- Horizontally scalable workers with bounded concurrency and polite,
  rate-limited outbound traffic.
- Provenance: every posting remembers which source, run and raw payload it came
  from. Source identity and canonical job identity are separate.
- Compliance: provider access policies, quotas, attribution and retention are
  data, enforced in code.

**Non-goals**

- Bypassing any access control (auth, CAPTCHA, bot protection). Not now, not later.
- Real-time (sub-minute) freshness. Minutes to an hour is the target.
- Full-web crawling. Discovery starts from seeds (domains, company lists) and
  looks at a handful of pages per company.
- Exactly-once delivery. We build *effectively-once* processing on top of
  at-least-once delivery (see [05-reliability](05-reliability.md)).

## Vocabulary

| Term | Meaning |
|------|---------|
| **Provider** | A kind of system we know how to read: `greenhouse`, `lever`, `rss`, `jsonld`, `adzuna`… Defined in code, listed in the provider registry. |
| **Source** | One concrete place to collect from: provider + locator. `greenhouse:stripe`, `rss:https://acme.com/jobs.xml`, `adzuna:q=golang&where=berlin`. |
| **Locator** | Provider-specific address of a source (board token, feed URL, query). Normalized into a `locator_key` for uniqueness. |
| **Collection mode** | What a fetch result *means*: `snapshot`, `incremental` or `search`. Drives lifecycle rules. |
| **Fetch run** | One attempt to collect a source. Durable row with state, lease and counters. |
| **Source posting** | A posting as seen in one source, identified by `(source_id, external_id)`. |
| **Job** | The canonical, cross-source job. Several source postings can point to one job. |
| **Discovery target** | A company/domain we want to find sources for. |
| **Discovery candidate** | A hypothesis "target X probably has source Y", produced by a detector and confirmed or rejected by a validator. |
| **Outbox** | A table of events written in the same transaction as the state change, published to NATS by the relay. |

## System context

```mermaid
flowchart LR
    subgraph inputs[Inputs]
        seeds[Seed lists<br/>companies.yaml, CSV, directories]
        ops[Operator CLI<br/>jobradar]
    end

    subgraph radar[job-radar]
        direction TB
        disc[Discovery]
        ing[Ingestion]
    end

    subgraph external[External systems]
        ats[ATS public board APIs<br/>Greenhouse, Lever, Ashby,<br/>SmartRecruiters, Personio…]
        sites[Company careers sites<br/>JSON-LD, sitemaps]
        feeds[RSS / Atom / XML feeds]
        aggr[Authorized aggregator APIs<br/>Adzuna, USAJOBS, Arbeitnow…]
    end

    downstream[Downstream consumers<br/>matcher, notifier, API, analytics]

    seeds --> disc
    ops --> radar
    disc -- reads homepages / careers pages --> sites
    disc -- validates --> ats
    ing -- polls --> ats
    ing -- polls --> sites
    ing -- polls --> feeds
    ing -- queries --> aggr
    ing -- posting & job events --> downstream
```

## Components

Each box is a separate binary under `cmd/`, built from one Dockerfile. All of
them are stateless; state lives in Postgres (authoritative), NATS (in-flight
work and events) and Redis (rebuildable caches, limits and indexes).

```mermaid
flowchart TB
    subgraph PG["PostgreSQL — source of truth"]
        direction LR
        t_targets[discovery_targets]
        t_cands[discovery_candidates]
        t_sources[sources]
        t_runs[fetch_runs]
        t_sp[source_postings]
        t_jobs[jobs]
        t_outbox[outbox]
        t_inbox[processed_messages]
    end

    subgraph NATS["NATS JetStream"]
        s_disc[[DISCOVERY<br/>work queue]]
        s_fetch[[FETCH<br/>work queue]]
        s_post[[POSTINGS<br/>events]]
        s_ctl[[CONTROL<br/>events]]
    end

    subgraph REDIS["Redis — rebuildable"]
        r_due[sched:due ZSET]
        r_rl[rate-limit buckets]
        r_quota[quota counters]
        r_cache[robots / HTTP caches]
    end

    coord[discovery-coordinator]
    dworker[discovery-worker ×N]
    sched[scheduler]
    fetcher[fetcher ×N]
    relay[outbox-relay]
    resolver[resolver]

    coord -- targets, promotions + outbox --> PG
    dworker -- candidates + outbox --> PG
    sched -- claim due sources, create fetch_runs + outbox --> PG
    sched <--> r_due
    fetcher -- claim run, persist postings + outbox --> PG
    fetcher <--> r_rl
    fetcher <--> r_quota
    fetcher <--> r_cache
    dworker <--> r_rl
    dworker <--> r_cache
    relay -- poll unpublished --> t_outbox
    relay -- publish --> NATS
    s_disc --> dworker
    s_disc --> coord
    s_fetch --> fetcher
    s_post --> resolver
    resolver -- jobs + outbox --> PG
    s_ctl --> coord
```

| Component | Responsibility | Scales | Notes |
|-----------|----------------|--------|-------|
| `discovery-coordinator` | Imports seeds into `discovery_targets`; decides when to detect, validate and promote; applies promotion policy; turns validated candidates into `sources`. | 1–2 replicas | Owns the discovery *state machine*. Doesn't do network I/O to external sites. |
| `discovery-worker` | Executes detect and validate tasks: fetches a target's homepage/careers page, runs detectors, probes candidate APIs with validators. Writes results + outbox events. | N, KEDA on lag | Stateless executor. All decisions go back to the coordinator. |
| `scheduler` | Finds due sources, creates a `fetch_run` per due source (one active run per source), writes a `fetch.requested` outbox event. Maintains the Redis due-index. Reaps expired leases and stuck runs. | 1–2 replicas | Safe to run several: claims use `FOR UPDATE SKIP LOCKED`. No leader election needed. |
| `fetcher` | Claims a fetch run with a lease, rate-limits, calls the provider's `Fetcher`, persists pages of postings, applies lifecycle rules, finalizes the run. | N, KEDA on lag | Bounded concurrency per pod; fencing tokens protect against stale workers. |
| `outbox-relay` | Publishes unpublished outbox rows to JetStream with `Nats-Msg-Id = event id`, then marks them published. | 1–3 replicas | Ordering is per-relay-batch only; consumers use versions. |
| `resolver` | Consumes posting events, links source postings to canonical `jobs` (company resolution + fingerprinting), emits `job.*` events. | N | Arrives in M8. Until then `source_postings.job_id` is NULL. |
| `jobradar` (CLI) | Operator tool: provision streams, fetch one source locally, rebuild Redis, replay dead letters, import seeds. | — | Not a long-running service. |

The existing `api`, `matcher` and `notifier` binaries become downstream
consumers in M11.

### Why these boundaries?

- **Coordinator vs worker** separates *decisions* (cheap, need consistency, few
  replicas) from *I/O* (slow, failure-prone, many replicas). Workers can crash
  at any time without leaving half-made decisions behind.
- **Scheduler vs fetcher** separates "what is due" from "doing it". The
  scheduler never waits on the network, so a slow provider can't delay
  scheduling of everything else.
- **Outbox relay as its own process** keeps "publish to NATS" off the hot path of
  every writer and gives one place to watch publish lag. It's tiny; it can be
  folded into the scheduler binary later if running it separately feels heavy.
- **Resolver separate from fetcher** keeps the fetch transaction small and lets
  identity logic evolve and be re-run (backfills) without refetching anything.

## Main flows

### 1. Scheduled fetch (the hot path)

```mermaid
sequenceDiagram
    autonumber
    participant S as scheduler
    participant PG as Postgres
    participant R as outbox-relay
    participant N as JetStream FETCH
    participant F as fetcher
    participant RL as Redis (rate limit)
    participant P as Provider API

    S->>PG: TX: claim due sources (SKIP LOCKED),<br/>insert fetch_runs(state=scheduled),<br/>insert outbox(fetch.requested)
    R->>PG: select unpublished outbox (SKIP LOCKED)
    R->>N: publish fetch.requested.<provider> (Nats-Msg-Id = event id)
    N-->>R: PubAck
    R->>PG: mark published
    N->>F: deliver message
    F->>PG: claim run: state=running, lease_token+1, lease_expires_at
    alt claim fails (already done / held)
        F->>N: Ack (nothing to do)
    end
    loop each page
        F->>RL: take token for host / credential
        F->>P: GET page (ETag, timeout, size limit)
        P-->>F: postings
        F->>PG: TX: check lease_token, upsert source_postings,<br/>outbox(posting.created/updated/reopened)
        F->>N: InProgress (extend AckWait) + extend lease
    end
    F->>PG: TX: check lease_token, apply lifecycle (close unseen if snapshot & complete),<br/>update source (cursor, etag, health), run=succeeded, outbox(fetch.completed)
    F->>N: Ack
```

### 2. Discovery

```mermaid
sequenceDiagram
    autonumber
    participant C as coordinator
    participant PG as Postgres
    participant N as JetStream (DISCOVERY tasks, CONTROL events)
    participant W as discovery-worker
    participant Web as Company site
    participant API as Provider API

    C->>PG: TX: import seeds → discovery_targets(pending) + outbox(discovery.detect.requested)
    N->>W: detect task (target_id)
    W->>PG: lease target
    W->>Web: GET homepage, /careers, robots.txt (rate-limited)
    W->>W: run detectors over documents (links, scripts, JSON-LD, feed links)
    W->>PG: TX: insert candidates ON CONFLICT DO NOTHING,<br/>target=detected, outbox(discovery.candidate.detected)
    N->>C: candidate detected
    C->>PG: TX: candidate=validating + outbox(discovery.validate.requested)
    N->>W: validate task (candidate_id)
    W->>API: probe locator (e.g. board API)
    W->>PG: TX: candidate=valid/invalid + evidence + outbox(discovery.candidate.validated)
    N->>C: candidate validated
    C->>PG: TX: policy check → insert sources ON CONFLICT DO NOTHING,<br/>candidate=promoted, outbox(source.created)
```

### 3. Canonical identity (M8)

The fetcher emits `posting.created` / `posting.updated` / `posting.closed`.
The resolver consumes them, resolves the company (by source → company link,
domain, or name), computes a job fingerprint, upserts `jobs`, sets
`source_postings.job_id`, recomputes the job's open/closed status from all of
its postings and emits `job.*` events. Details in [02-data-model](02-data-model.md#canonical-identity).

## Deployment view

```mermaid
flowchart LR
    subgraph k8s[Kubernetes namespace job-radar]
        coordD[Deployment<br/>discovery-coordinator]
        dwD[Deployment<br/>discovery-worker]
        schedD[Deployment<br/>scheduler]
        fetchD[Deployment<br/>fetcher]
        relayD[Deployment<br/>outbox-relay]
        resD[Deployment<br/>resolver]
        migJ[Job<br/>migrate + stream provisioning]
        keda1[KEDA ScaledObject<br/>nats-jetstream lag]
        keda2[KEDA ScaledObject<br/>nats-jetstream lag]
        otel[OTel Collector]
    end
    pg[(Postgres<br/>managed)]
    nats[(NATS cluster<br/>3 nodes, R3 streams)]
    redis[(Redis)]
    prom[Prometheus] --> graf[Grafana]

    keda1 -. scales .-> fetchD
    keda2 -. scales .-> dwD
    k8s --> pg
    k8s --> nats
    k8s --> redis
    otel --> prom
```

- Every service exposes `/healthz` (process alive), `/readyz` (dependencies
  reachable) and `/metrics` on an admin port, and shuts down gracefully on
  SIGTERM: stop pulling messages, finish or abandon in-flight work within the
  termination grace period, release leases.
- KEDA scales `fetcher` and `discovery-worker` on JetStream consumer pending
  count. Max replicas are capped by *outbound politeness*, not CPU — more
  workers than the rate limits allow only means more waiting.
- Migrations and stream provisioning run as a pre-deploy Job. Services verify
  stream config at startup but don't create streams in production.

## Observability

- **Traces (OpenTelemetry):** trace context is captured when an outbox row is
  written (stored in `outbox.headers`), forwarded as a `traceparent` NATS
  header by the relay, and continued by consumers. One trace covers
  schedule → publish → fetch → persist.
- **Metrics (Prometheus):** see the list in
  [05-reliability](05-reliability.md#what-we-measure). The key ones are
  outbox publish lag, consumer pending/redeliveries, fetch run outcomes by
  provider and error class, rate-limit wait time, sources overdue, and
  postings opened/closed per run.
- **Logs:** `log/slog` JSON with `run_id`, `source_id`, `provider`, `trace_id`.

## Scale assumptions

| Quantity | Design target |
|----------|---------------|
| Sources | 50,000 (headroom to ~250k without redesign) |
| Default fetch interval | 30–60 min for ATS snapshot sources; per-quota for aggregators |
| Fetch rate | ~15–30 runs/s at 50k sources |
| Open source postings | ~2–5 million |
| Posting events | ~50–200/s at peak, mostly `updated` |
| Largest single source | ~10k postings (big enterprise boards) |

At these numbers Postgres on one reasonable instance is enough. The hard limits
are external: provider rate limits and politeness per host.

## Repository layout (target)

```
cmd/
  discovery-coordinator/   discovery-worker/   scheduler/
  fetcher/                 outbox-relay/       resolver/
  jobradar/                operator CLI
  api/ matcher/ notifier/  downstream product (M11)
internal/
  posting/      normalized domain types: Posting, Location, Compensation
  source/       Source, Kind, CollectionMode, AccessPolicy, contracts, Registry
  provider/     one package per provider: greenhouse, lever, ashby, rss, jsonld, adzuna…
  discovery/    Target, Candidate, Detector/Validator contracts, detectors
  fetch/        fetch-run orchestration: claim, lease, persist, finalize, lifecycle
  schedule/     due-source claiming, intervals, backoff
  outbox/       write helper + relay loop
  queue/        JetStream streams/consumers config, publish/consume helpers, inbox
  store/        pgx pool, sqlc-generated queries (store/db), storetest harness
  seed/         seed-file parsing and import
  ratelimit/    Redis GCRA limiter, quota counters
  httpx/        polite HTTP client: UA, timeouts, size limit, robots, Retry-After
  telemetry/    slog, OTel, Prometheus setup
  config/       env config (existing)
migrations/     golang-migrate SQL, also the sqlc schema
queries/        sqlc query files
deploy/         docker/, k8s/
docs/architecture/
```
