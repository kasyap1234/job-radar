# 08 — Decision log

Short records of the important decisions: what we chose, what else we
considered, and when to revisit. New decisions get appended. Changed ones are
marked *superseded* with a link, never deleted.

| # | Decision | Alternatives | Why | Revisit when |
|---|----------|--------------|-----|--------------|
| D1 | **Postgres is the only source of truth.** Redis and NATS hold rebuildable or re-derivable state. | Redis as scheduler of record; JetStream KV for state | One place to look when debugging; constraints, joins and transactions; backups already exist | Never for correctness; caches can grow |
| D2 | **Transactional outbox + polling relay** for every event and task | Direct publish after commit; CDC (Debezium/WAL); Postgres-only queues | Removes the dual-write bug with the fewest moving parts | Relay lag p99 > 5s at real load → LISTEN/NOTIFY, then CDC |
| D3 | **At-least-once delivery + idempotent handlers.** No exactly-once claims. | JetStream "exactly-once" (dedupe + double ack) as the main guarantee | Dedupe windows are finite and redeliveries aren't publishes. Idempotency covers everything. | — |
| D4 | **Leases with fencing tokens in Postgres**, using the DB clock | Postgres advisory locks; Redis locks (Redlock); NATS-only ownership | Advisory locks are tied to a connection (bad with pools and long HTTP calls); Redis locks can't fence writes to Postgres; the token check lives in the same DB as the writes | — |
| D5 | **One active run per source via `sources.active_run_id`** | Partial unique index on `fetch_runs` | Survives partitioning `fetch_runs` by time | — |
| D6 | **Three collection modes with distinct lifecycle rules** (`snapshot`, `incremental`, `search`) | One generic "seen/not seen" rule | Absence means different things per mode; a single rule either closes live jobs or never closes dead ones | A new source type doesn't fit any mode |
| D7 | **Snapshot closes need a complete run, 2 consecutive misses, and a mass-close guard** | Close on first miss | Provider glitches and offset paging would close live jobs; one interval of delay is cheap | Users complain about stale open jobs → per-provider hysteresis of 1 |
| D8 | **Separate source-posting identity from canonical job identity**; async resolver | Dedupe at ingest time into one table | Exact keys never change; inferred identity can be re-run; wrong merges are fixable | — |
| D9 | **Per-page transactions; closes only at finalize** | One TX per run | Short locks, bounded WAL bursts, partial progress survives crashes | — |
| D10 | **Provider = struct in a registry; interfaces only for Fetcher/Detector/Validator** | One big `Provider` interface; plugin system; `init()` registration | Optional capabilities as nil fields; explicit wiring; no hidden global state | — |
| D11 | **No repository interfaces over sqlc; integration tests on real Postgres** | Hand-written `Store` interfaces + mocks | SQL bugs (locks, constraints, TX scope) are the bugs that matter here, and mocks hide them | Tests get too slow → per-test DB templates |
| D12 | **Thin tasks, fat-enough events, no descriptions in events** | Full payloads everywhere; IDs only everywhere | Tasks must act on current state; consumers mostly need summary fields; restricted text stays in one store with retention | — |
| D13 | **Rate limits per host (and per credential), GCRA in Redis; admission control in the scheduler** | Per-source limits; in-memory limiters per pod | Politeness is about the host; global limits need shared state; admission avoids queues of tasks waiting on limiters | — |
| D14 | **Redis due-index is optional, behind a benchmark (M5)** | Redis ZSET as the primary scheduler | PG partial index is enough at 50k sources; don't add a moving part without numbers | Benchmark in M5 |
| D15 | **Error classes drive retries; transient fetch errors retry at the next schedule, not immediately** | Immediate retries with backoff inside a run | Protects struggling providers; the scheduler already spreads load with jitter | — |
| D16 | **Never bypass access controls; 401/403/challenge → `blocked`, human decides** | Retry with other UAs/IPs/headless browsers | Legal and ethical. Non-negotiable | Never |
| D17 | **Provider policies (limits, attribution, retention, terms review) live in code** | DB table editable at runtime | Reviewed in PRs, versioned, tested; changes are rare | Ops needs to change limits without deploys → per-source `settings` overrides (stricter only) |
| D18 | **Keep golang-migrate**; sqlc reads the same `migrations/` directory | Atlas, goose, tern | Already set up in the Makefile; sqlc supports its format | — |
| D19 | **`text` + `CHECK` instead of Postgres `ENUM`** | `CREATE TYPE … AS ENUM` | Easier to evolve and roll back | — |
| D20 | **Pull consumers + per-pod semaphore** for bounded concurrency | Push consumers; unbounded goroutines | Workers take only what they can run; backpressure is natural | — |
| D21 | **Undocumented internal endpoints (e.g. Workday career-site JSON) are out of scope** | Integrate them because they're reachable | Not published for third-party use; brittle; terms risk. JSON-LD on company sites covers many of these companies | A vendor publishes an official API or partner feed |
| D22 | **Integration tests get their own database, copied from a migrated template** (`storetest`) | One shared test DB with truncation; testcontainers per package | Copies take milliseconds, tests can't see each other's rows and can run in parallel; template name includes a hash of the migrations so schema changes rebuild it | Tests need NATS/Redis too → same idea per test (unique stream/key prefixes) |
| D23 | **No `WithTx` helper; use `pgx.BeginFunc`** | Custom transaction wrapper | pgx already commits on nil, rolls back on error or panic | Need retries on serialization failures → small wrapper then |

## Open questions for review (M0)

Please answer or push back on these before M1 starts:

1. **Scale target.** Is 50k sources the right design point? (It drives Postgres
   sizing, partitioning in M10 and the KEDA caps.)
2. **Product direction.** Is the alerting product (M11) still the end goal, or
   is the ingestion platform itself the product now? This changes whether
   `api`/`matcher`/`notifier` stay in `cmd/` as placeholders.
3. **Aggregators.** Which ones matter to you? Several (Arbeitnow, Remotive,
   RemoteOK) restrict commercial use or redistribution. Is this project personal,
   or might it become commercial or public?
4. **Descriptions.** Store full descriptions by default for ATS sources (useful
   for matching, costs ~5–10 KB per posting), or only for sources whose terms
   clearly allow it?
5. **Who writes what.** Which pieces do you want to write yourself as learning
   exercises? Good candidates: the GCRA Lua script (M5), `decideSnapshotClose`
   (M3), the fence-checked page transaction (M3), a detector (M7).
6. **Existing `internal/ats` work in progress** (`greenhouse.go`, `job.go`):
   finish it yourself as the M2 Greenhouse fetcher, or have it migrated?
