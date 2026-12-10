# 07 — Implementation plan: milestones, checklists, acceptance criteria

Each milestone ends in something that runs and can be demonstrated, and adds
**one** new idea at a time. Don't start the next milestone until the current
one's acceptance criteria pass and the "learn" questions can be answered
without looking at the code.

Status legend: ☐ not started · ◐ in progress · ☑ done

| # | Milestone | Status | New idea it teaches |
|---|-----------|--------|---------------------|
| M0 | Architecture and contracts | ☑ | Designing before building; failure-first thinking |
| M1 | Foundations | ◐ | pgx, sqlc, migrations, slog, polite HTTP client, test harness |
| M2 | Provider framework + first three ATS | ☐ | Interfaces at real seams, fixtures, normalization |
| M3 | Durable ingestion on Postgres | ☐ | Fetch runs, leases, fencing, lifecycle semantics |
| M4 | Outbox + JetStream | ☐ | Transactional outbox, at-least-once, idempotent consumers, DLQ |
| M5 | Redis: rate limits, quotas, due-index | ☐ | Distributed rate limiting (GCRA), rebuildable state |
| M6 | More providers and collection modes | ☐ | Incremental and search semantics, attribution, retention |
| M7 | Discovery | ☐ | State machines, detectors/validators, confidence and review |
| M8 | Canonical identity | ☐ | Entity resolution, versioned projections, backfills |
| M9 | Observability | ☐ | OpenTelemetry across async boundaries, SLOs, dashboards |
| M10 | Production on Kubernetes | ☐ | KEDA, partitioning, load and chaos testing |
| M11 | Product layer (alerts) | ☐ | Downstream consumers; the original job-radar idea |

Observability isn't saved for M9: every milestone ships its own metrics and
structured logs. M9 adds tracing across NATS, dashboards and alerts.

---

## M0 — Architecture and contracts

- ☑ Repo audit ([00-repo-audit](00-repo-audit.md))
- ☑ CLAUDE.md updated for AI-assisted, learning-first work
- ☑ README roadmap replaced with these milestones
- ☑ Overview, data model, contracts, messaging, reliability, provider matrix, decisions
- ◐ Your review: open questions in [08-decisions](08-decisions.md) still need answers

**Accept when:** you can explain, without notes, why the outbox exists, what
a fencing token prevents, and why `snapshot` and `search` sources close
postings differently.

---

## M1 — Foundations

- ☑ Placeholder binaries removed (`api`, `scheduler`, `fetcher`, `matcher`, `notifier` come back in M3/M4/M11); build is green
- ☑ `internal/config`: helpers only (`Required`, `String`); each command builds its own settings
- ☐ `internal/telemetry`: `slog` JSON logger; Prometheus registry; `/healthz`, `/readyz`, `/metrics` admin server; graceful shutdown helper
- ☑ `internal/store`: pgx pool (`store.Open`); transactions via `pgx.BeginFunc` (no custom helper needed); sqlc config (`sqlc.yaml`, `queries/`), `make sqlc`, `make sqlc-check`
- ☑ Migrations `000001`: `companies`, `company_aliases`, `sources`, `fetch_runs`, `source_postings` (without `job_id`, which arrives in M8), `outbox`, `processed_messages`, `dead_letters`
- ☐ `internal/httpx`: polite client (UA with contact URL, timeouts, body cap, `Retry-After` parsing, conditional GET helpers)
- ☑ Integration test harness: `internal/store/storetest` (template database + one copy per test), tests tagged `integration`, `make test-integration`
- ☑ CI: migrations up/down/up, integration tests and an idempotent import against a Postgres 18 service container; sqlc drift check
- ☑ `jobradar sources import configs/companies.yaml` → `companies` + `sources` rows (`make import-sources`)

**Accept when:**
- `make migrate-up && make migrate-down && make migrate-up` is clean.
- Importing `companies.yaml` twice creates each source once (idempotent import).
- A request through `httpx` to a test server that returns 2 GiB is cut at the cap; one that never answers times out.
- `make check` and `make test-integration` pass in CI.

**Learn:** Why `CHECK` constraints instead of Postgres enums? What does
`pgxpool` do when Postgres restarts? What's the difference between a
transaction's isolation level and a row lock?

---

## M2 — Provider framework + Greenhouse, Lever, Ashby

- ☐ `internal/posting`: `Posting`, `Location`, `Compensation`, `Validate`, `ContentHash`
- ☐ `internal/source`: kinds, modes, errors, `AccessPolicy`, `Provider`, `Registry`
- ☐ `internal/provider/greenhouse|lever|ashby`: `Fetcher` + `NormalizeLocator`, fixtures in `testdata/`
- ☐ Lever pagination; EU host support
- ☐ Error classification from HTTP status (404 → `ErrNotFound`, 401/403/challenge → `ErrBlocked`, 429 → `RateLimitedError`)
- ☐ `jobradar fetch --provider greenhouse --locator '{"token":"stripe"}'` prints normalized postings (no DB)
- ☐ Migrate existing `internal/ats` code into the new packages (see audit)

**Accept when:**
- Fixture tests cover: normal board, empty board, 404, 403 with HTML, 429 with `Retry-After`, malformed JSON, unknown extra fields.
- `ContentHash` is stable across key reordering in the raw JSON (test).
- `NewRegistry` rejects duplicate keys and missing fetchers (test).
- `jobradar fetch` works against the three live providers for 3 companies each.

**Learn:** Why is `Provider` a struct and `Fetcher` an interface? Why do
fetchers emit pages instead of returning a slice?

---

## M3 — Durable ingestion on Postgres (single process)

- ☐ Scheduler claim (T1) with `active_run_id`, jitter; in-process loop for now
- ☐ Fetch orchestrator: claim (T2), per-page persist with fence check (T3), finalize (T4), abort (T5)
- ☐ Change-only upserts (`content_hash`), `version` bumps
- ☐ Snapshot lifecycle: seen-set close, hysteresis, `decideSnapshotClose` guard (pure, table-tested)
- ☐ Error class → run state → source status/backoff (table in 05-reliability)
- ☐ Reaper: stuck `scheduled`, expired `running`
- ☐ Bounded worker pool with per-run context timeouts; graceful shutdown
- ☐ Metrics: `fetch_runs_total`, `fetch_run_duration_seconds`, `sources_overdue`, `snapshot_guard_trips_total`

**Accept when:**
- Running the single binary against the 27 seeded boards keeps `source_postings` correct for 24h (spot-check 5 boards by hand with `curl | jq length` vs `SELECT count(*) … WHERE status='open'`).
- Test: a fixture board loses 2 postings → closed only after the second complete run.
- Test: a fixture board returns `[]` → nothing closes, run marked `suspect_result`.
- Test: two workers claim the same run → exactly one proceeds; a worker with an old token can't commit a page (integration test with two goroutines and a forced lease expiry).
- `kill -9` during a run → after restart, the run completes (via reaper or reclaim), no duplicate postings (unique constraint never violated, verified by query).

**Learn:** Predict what happens if the fence check doesn't use `FOR UPDATE`.
Why is the snapshot close in finalize and not per page?

---

## M4 — Outbox + NATS JetStream; split into services

- ☐ Do the `nats` CLI exercise in 04-messaging by hand first
- ☐ `internal/outbox`: insert helper (captures trace context), relay loop with backoff, cleanup
- ☐ `internal/queue`: stream/consumer definitions, `jobradar streams apply`, pull-consumer runner with the handler contract (Ack/Nak/Term/dead-letter/InProgress)
- ☐ `internal/events`: payload types + golden tests
- ☐ Split binaries: `scheduler`, `fetcher`, `outbox-relay`
- ☐ Posting events written in T3/T4; `fetch.completed` in T4
- ☐ `jobradar dlq list|replay`
- ☐ Compose: services wired with healthchecks; `make app-up` runs the pipeline
- ☐ Scheduler admission: pause when unpublished outbox or `FETCH` pending > threshold
- ☐ Metrics: outbox lag, relay results, consumer pending (scraped from NATS monitoring), dead letters

**Accept when (chaos script in `scripts/chaos/`):**
- `kill -9` each service in turn during load → no lost runs, no duplicate postings, every `posting.*` row in `outbox` is eventually published once (JetStream message count by `Nats-Msg-Id` = outbox rows).
- Stop NATS for 10 minutes → outbox grows, nothing lost, system catches up after restart.
- Inject a poison message → lands in `dead_letters` after 5 deliveries, replay works after the fix.
- Duplicate a `fetch.requested` by hand → second is acked without work.

**Learn:** Draw the crash windows of "publish then commit" vs "commit then
publish" vs outbox. Which duplicate does JetStream dedupe catch, and which
does it not?

---

## M5 — Redis: rate limits, quotas, due-index

- ☐ Try GCRA by hand in `redis-cli` with `EVAL` first
- ☐ `internal/ratelimit`: GCRA Lua script, per-host and per-credential keys, wait-or-give-back logic
- ☐ Quota counters with rebuild from `fetch_runs.requests`
- ☐ robots.txt cache
- ☐ Scheduler per-provider admission based on host capacity
- ☐ `sched:due` ZSET + reconciler + PG fallback, **behind a flag**, with a benchmark vs the PG-only path
- ☐ `jobradar redis rebuild`
- ☐ Metrics: `ratelimit_wait_seconds`

**Accept when:**
- With 8 fetcher replicas and a fake provider limited to 5 req/s, observed rate stays ≤ 5 req/s (+burst) for 10 minutes.
- `FLUSHALL` mid-run → system recovers without errors; quotas reflect the day's real usage.
- Benchmark result recorded in 08-decisions (keep or drop the ZSET).

**Learn:** Why a Lua script and not `GET` + `SET` from Go? What breaks if two
pods use their own in-memory limiter?

---

## M6 — More providers and collection modes

- ☐ ATS: `smartrecruiters` (paging + detail fetch for changed IDs), `personio` (XML), `breezy`, `recruitee` (after verification)
- ☐ `rss` (incremental + TTL close), `xmlfeed`
- ☐ `jsonld` careers-site provider with robots.txt and `MaxPages`
- ☐ One keyed aggregator (`adzuna` or `usajobs`) in `search` mode: quota checks, attribution in postings/events, `retain_until`
- ☐ Incremental cursor committed in T4; TTL close job
- ☐ Retention job: null `raw` after policy, hard-delete expired postings, emit `posting.purged`
- ☐ Provider matrix rows updated to `probed` with review dates

**Accept when:**
- Test: incremental source never closes by absence; closes on TTL; cursor never ahead of committed postings (crash between pages and finalize → cursor unchanged).
- Test: search source with retention 14d → postings deleted after 14d, `posting.purged` emitted.
- Attribution present in every event from providers that require it.
- A disallowed path in robots.txt is never requested (test against a fake site).

**Learn:** For each mode, what does "not in this result" mean? Where would a
search source's postings wrongly close if we reused snapshot logic?

---

## M7 — Discovery

- ☐ Migrations: `discovery_targets`, `discovery_candidates`
- ☐ `jobradar discovery import <file>` → targets (idempotent)
- ☐ `discovery-worker`: document fetch (homepage + careers links, ≤ 5 docs, robots.txt), detectors (`ats-link`, `ats-embed`, `jsonld`, `feed-link`, `slug-guess`), validators per provider
- ☐ `discovery-coordinator`: state machine via conditional transitions, promotion policy, `needs_review` queue, re-detection schedule
- ☐ `jobradar discovery review` (approve/reject)
- ☐ Metrics: targets by state, candidates by detector/outcome, precision of auto-promotion (sampled review)

**Accept when:**
- From a list of 500 company domains: ≥ 1 valid source found for most companies that have a public board; spot-check 50 promotions by hand, ≥ 95% correct.
- Test: `greenhouse:<token>` whose board name doesn't match the target → `invalid` or `needs_review`, never auto-promoted.
- Replaying every `discovery.*` event twice changes nothing (idempotency test).

**Learn:** Why do detectors not do network calls? What's the cost of a false
positive vs a false negative here?

---

## M8 — Canonical identity

- ☐ Migration: `jobs`; `source_postings.job_id` FK
- ☐ Company resolution (source company, domain alias, normalized name)
- ☐ Title/location normalization; fingerprint; URL-link rule for aggregator postings
- ☐ `resolver` consumer with version checks; `job.*` events
- ☐ `jobradar resolver backfill` (re-run rules over all postings)

**Accept when:**
- The same Stripe job seen via Greenhouse and an aggregator maps to one `job` (fixture-based test).
- Changing a normalization rule and running backfill updates `job_id`s without refetching.
- Out-of-order `posting.updated` / `posting.created` produce the same final job state (test).

---

## M9 — Observability

- ☐ OTel SDK + collector in compose; trace context through outbox headers → NATS → consumers
- ☐ Grafana dashboards: pipeline overview, provider health, discovery funnel, NATS/Postgres/Redis
- ☐ Alert rules from 05-reliability; SLOs: "95% of active sources fetched within 1.5× their interval", "outbox p99 publish lag < 5s"

**Accept when:** one trace shows scheduler → relay → fetcher → resolver for a
single posting; each alert has been triggered on purpose once.

---

## M10 — Production on Kubernetes

- ☐ Manifests (Kustomize): Deployments, Services, ConfigMaps, Secrets, PDBs, resource requests/limits, probes
- ☐ Migration + stream-provisioning Job
- ☐ KEDA `ScaledObject`s for `fetcher` and `discovery-worker` (nats-jetstream lag), max replicas set by provider capacity
- ☐ `fetch_runs` partitioned by week; retention by dropping partitions
- ☐ Fake-provider load test: 50k sources, 30 runs/s for 1h
- ☐ Chaos: kill pods, NATS node, Redis, Postgres failover; record what broke in `docs/notes/`

**Accept when:** 50k sources run for 24h within SLOs; every chaos experiment
ends with no lost or duplicated postings (verification queries in the runbook).

---

## M11 — Product layer (the original job-radar)

- ☐ `matcher` consuming `job.*` against user filters (remote/country, visa, stack, salary)
- ☐ `notifier` (Telegram/Discord) with idempotent delivery (`processed_messages` + provider idempotency where possible), attribution in messages
- ☐ `api`: users, filters, recent matches; honors retention (`posting.purged`)

**Accept when:** an alert reaches a phone within ~5 min of a posting appearing,
and `kill -9` on any service never sends a duplicate alert.
