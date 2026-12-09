# 05 — Reliability: transactions, guarantees, failure scenarios, trade-offs

## Guarantees in one table

| Property | Guarantee | Mechanism |
|----------|-----------|-----------|
| State change ⇒ event | Every committed state change that has an event eventually gets that event published | Transactional outbox |
| Event ⇒ state change | No event is published for a change that rolled back | Outbox row is in the same TX |
| Delivery | At-least-once | JetStream explicit ack + redelivery |
| Processing | Effectively once (duplicates have no extra effect) | Conditional state transitions, version checks, inbox table |
| Fetch runs per source | At most one active at a time | `sources.active_run_id` set in the scheduler's claim TX |
| Stale workers | A worker that lost its lease can't write | Fencing token (`lease_token`) checked under `FOR UPDATE` in every write TX |
| Ordering | Per aggregate, by `version`, not by arrival | Versioned events; consumers drop older versions |
| Snapshot closes | Never on partial or suspicious results | `complete` flag, hysteresis, mass-close guard |
| Incremental cursors | Never ahead of committed data | Cursor saved in the same TX as the last page's effects |
| Redis loss | No data loss; brief burst and slower scheduling | Redis holds only rebuildable state |
| NATS loss (whole cluster) | No data loss; processing pauses | Outbox keeps unpublished events; reaper re-emits tasks for runs that never started |
| Postgres loss | Everything stops (it's the source of truth) | Managed HA + backups. Not designed around |

"Exactly once" is not claimed anywhere. It isn't achievable across a network
boundary with an external API, and pretending it is leads to designs that break
quietly. What we can do is make the second (and third) time harmless.

## The outbox pattern

**The problem — dual writes.** A fetcher commits new postings and then
publishes `posting.created`. If it crashes between the two, the event is lost
forever. If it publishes first and then the commit fails, consumers act on data
that doesn't exist. No ordering of two separate writes fixes this.

**The fix.** Write the event into an `outbox` table in the *same* transaction as
the change. A separate relay publishes rows and marks them done. Postgres's
atomic commit now covers both "the change" and "the intent to announce it".

Analogy: instead of mailing a letter on your way out (and maybe forgetting),
you drop it in the office out-tray in the same motion as filing the document.
The mail room empties the tray. It might occasionally send a letter twice, so
letters carry a reference number and recipients ignore repeats.

```mermaid
sequenceDiagram
    participant W as Writer (any service)
    participant PG as Postgres
    participant R as outbox-relay
    participant JS as JetStream

    W->>PG: TX: change rows + INSERT outbox, COMMIT
    loop every 200–500 ms (or on NOTIFY)
        R->>PG: BEGIN, SELECT … WHERE published_at IS NULL AND next_attempt_at <= now()<br/>ORDER BY next_attempt_at LIMIT 200 FOR UPDATE SKIP LOCKED
        R->>JS: PublishAsync × N (Nats-Msg-Id = outbox.id)
        JS-->>R: PubAcks
        R->>PG: UPDATE published_at = now() for acked,<br/>attempts+1 and next_attempt_at = backoff for failed, COMMIT
    end
```

Relay rules:

- **Publishing inside the transaction** is the one allowed network call inside
  a TX. It keeps the relay simple (the row lock *is* the claim), and it's
  bounded: batches ≤ 200, PubAck timeout 5s, `idle_in_transaction_session_timeout`
  of 15s on the relay's connection. Alternative: claim rows with a lease column,
  commit, publish, then mark. That's more moving parts for no gain at our volume.
- **Crash after PubAck, before marking published** → row is published again.
  JetStream drops it if it's within the 10-minute dedupe window. Otherwise
  consumers absorb it (idempotency). This is the expected duplicate path.
- **Failed publish** (stream full with Discard New, NATS down) → the row gets
  `next_attempt_at = now() + backoff(attempts)`, so one stuck subject (a full
  `FETCH`) doesn't block `POSTINGS` events behind it.
- **Several relays** can run: `SKIP LOCKED` hands each a different batch. The
  cost is that global publish order isn't preserved, which is fine because
  consumers order by `version`.
- **Latency**: polling adds up to ~500ms. `LISTEN/NOTIFY` (writers
  `NOTIFY outbox` in the TX) can wake the relay immediately; polling stays as
  the fallback because notifications are lost while the relay is disconnected.

Alternatives considered:

| Option | Why not (for now) |
|--------|-------------------|
| Publish directly after commit | Loses events on crash. The bug the outbox exists to fix. |
| CDC (Debezium / logical replication → NATS) | No polling, preserves commit order, but adds a heavy component (Kafka Connect or a custom WAL reader) and couples events to table shapes. Worth revisiting if the relay becomes a bottleneck. |
| Postgres as the only queue (`SKIP LOCKED` task tables, no NATS) | Honestly viable at this scale and simpler. We use NATS for fan-out events with replay, independent consumer positions, KEDA scaling on lag, and because learning it is a goal. The outbox keeps NATS optional for correctness. |
| NATS KV / JetStream as source of truth | Weak querying, no joins or constraints. Postgres stays authoritative. |

## Transaction boundaries

Rule: **one transaction = one decision**, kept short, and **no network I/O
inside** (except the relay, above).

| # | Who | Inside the transaction | Outside (before/after) |
|---|-----|------------------------|------------------------|
| T1 | scheduler | Claim due sources (`FOR UPDATE SKIP LOCKED`), insert `fetch_runs`, set `active_run_id` + next `next_fetch_at`, insert `fetch.requested` outbox rows | Redis due-index update (after commit, best effort) |
| T2 | fetcher | Claim run: `state=running`, `lease_token+1`, `lease_expires_at` | Load source row; check quota/robots; HTTP |
| T3 | fetcher, per page | Fence check (`FOR UPDATE` on the run), upsert changed `source_postings`, outbox `posting.created/updated/reopened`, bump run counters, extend lease | Fetching the next page |
| T4 | fetcher, finalize | Fence check; lifecycle (snapshot close / incremental removals); update source (cursor, ETag, health, `open_postings`, clear `active_run_id`); run → `succeeded`/`failed`; outbox `posting.closed`, `fetch.completed`, `source.status_changed` | NATS Ack (after commit) |
| T5 | fetcher, abort on shutdown | Fence check; run back to `scheduled`, lease cleared | Nak(0) so another worker takes it now |
| T6 | relay | See above | — |
| T7 | discovery-worker | Lease target/candidate · then later: insert candidates (`ON CONFLICT DO NOTHING`) or validation result + outbox | Fetching documents, probing APIs |
| T8 | coordinator | Conditional state transition + outbox (request validation, promote → insert `sources ON CONFLICT DO NOTHING`, `source.created`) | — |
| T9 | resolver | (inbox insert) + upsert job + set `job_id` + recompute job status + outbox `job.*` | — |
| T10 | scheduler reaper | Expired/stuck runs → re-emit outbox task or `abandoned` + clear `active_run_id` + source backoff | — |

Why a transaction **per page** (T3) instead of one per run? A single TX for a
10k-posting board holds locks and a snapshot for the whole fetch (seconds to
minutes, including network waits), bloats WAL in one burst, and makes a crash
on page 9 of 10 throw everything away. Per-page commits are safe because
nothing irreversible happens until T4: pages only create/update postings,
and **closing** (the dangerous part) happens once, at the end, only if the run
was complete.

Ack ordering: **commit, then ack**. Crash between them → redelivery → the
claim in T2 finds the run already `succeeded` → Ack, done. The reverse order
(ack, then commit) can lose work.

## Leases and fencing tokens

A lease says "worker A owns run 42 until 10:05". Leases expire, which is how
we recover from crashed workers. But expiry creates a new failure: a worker
that's paused (GC, laptop sleep, network partition) wakes up *after* its lease
was handed to worker B and keeps writing.

The fix is a **fencing token**: a number that goes up every time the lease
changes hands. Every write checks it.

```mermaid
sequenceDiagram
    participant A as fetcher A
    participant PG as Postgres
    participant B as fetcher B

    A->>PG: claim run 42 → lease_token = 7
    Note over A: long GC pause / partition…
    Note over PG: lease_expires_at passes
    B->>PG: claim run 42 (expired) → lease_token = 8
    B->>PG: page TX: fence check token 8 ✓, write
    A->>PG: page TX: fence check token 7 ✗ (0 rows)
    A->>A: ROLLBACK, stop work, don't ack
    B->>PG: finalize with token 8 ✓
```

Details that matter:

- Lease times come from Postgres `now()`, never from the worker clock, so clock
  skew between pods can't make two workers both believe they hold a lease.
- The fence check takes `FOR UPDATE` on the run row. If B's claim and A's write
  race, one waits for the other. Check-then-write can't interleave.
- Lease TTL (90s) > heartbeat interval (30s) × 2, so one missed heartbeat
  doesn't lose the lease. The NATS `InProgress()` heartbeat is sent on the same
  ticker, so NATS redelivery and lease expiry stay roughly aligned.
- The same pattern (lease + token) is used for discovery targets and candidates.

## Idempotency, in layers

| Layer | Catches | Doesn't catch |
|-------|---------|---------------|
| JetStream dedupe (`Nats-Msg-Id`, 10 min) | Relay re-publishes shortly after a crash | Anything older than the window; redeliveries (same message, not a new publish) |
| Conditional state transitions (`WHERE state = …`, fencing) | Duplicate tasks, replayed control events | Effects that aren't guarded by state |
| Upserts with natural keys (`(source_id, external_id)`, `fingerprint`, `(provider, locator_key)`) | Re-processing the same data | — |
| Version checks (`WHERE version < $v`) | Out-of-order and stale events | — |
| Inbox (`processed_messages`) | Everything else, e.g. "send a notification" | Effects outside Postgres (needs the external system to accept an idempotency key) |

## Retry and backoff policy

Errors are classified once, in the fetch orchestrator, and the class decides
everything else:

| Error class | Example | Run state | Retried by | Source effect |
|-------------|---------|-----------|------------|---------------|
| `transient` | timeout, 5xx, connection reset | failed | next schedule (no immediate retry) | `failing`, `next_fetch_at = now + min(interval × 2^failures, 24h) ± jitter` |
| `rate_limited` | 429, 503 + `Retry-After` | failed | next schedule | `next_fetch_at = now + max(Retry-After, interval)`; host limiter slowed for 10 min |
| `not_found` | 404 on the board root | failed | next schedule | after 3 in a row → `retired` |
| `blocked` | 401, 403, CAPTCHA, bot challenge page | failed | **never automatically** | `blocked`; alert; a human decides |
| `policy` | robots disallow, quota exhausted, provider disabled | failed | after quota reset / never | quota: delay to reset; robots/disabled: `blocked` |
| `parse` | schema changed | failed | next schedule | `failing`; alert when many sources of one provider fail at once (it's us, not them) |
| `suspect_result` | empty or collapsed snapshot | succeeded, no closes | — | `needs_review` if it repeats |
| `internal` | our bug, DB error | message Nak'd with delay | NATS redelivery (max 5) → dead letter | unchanged |

Why not retry `transient` immediately inside the run? A provider that's down
for 30 seconds will be fine at the next scheduled fetch, and immediate retries
from thousands of sources are how you DDoS a struggling provider. Retries
belong to the scheduler, spread out with jitter.

## Rate limiting, quotas and politeness

- **Per host, not per source.** All 20k Greenhouse sources share
  `boards-api.greenhouse.io`. Limits are keyed by host (and by credential for
  keyed APIs). That also sets **capacity**: at 10 req/s to one host, at most
  36k fetches/hour for that provider, whatever the replica count.
- **Algorithm: GCRA** (generic cell rate algorithm, a token bucket that stores
  one timestamp per key) in a single Redis Lua script, so check-and-update is
  atomic across all pods. Returns "allowed" or "retry in X".
- **Wait or give back.** If the wait is short (< 5s) the fetcher sleeps
  (ctx-aware). If longer, it releases the run (T5) and Naks with that delay,
  so a worker slot isn't held hostage by one busy host.
- **Admission control in the scheduler.** The scheduler doesn't claim more
  sources per provider per tick than that provider's host capacity allows. Tasks
  then don't pile up in `FETCH` only to wait on the limiter. When demand exceeds
  capacity, the effective interval stretches, and the "overdue sources"
  metric says so.
- **Quotas** (daily API limits): `INCRBY quota:{provider}:{credential}:{date}`
  before each request. The authoritative count is `SUM(fetch_runs.requests)`,
  so the counter can be rebuilt.
- **Politeness defaults** in `internal/httpx`: identifying User-Agent with a
  contact URL, 15s timeout, body capped (20 MiB), conditional GET, `Retry-After`
  honored, robots.txt (cached 24h) for website crawling, max 2 in-flight
  requests per host per pod.

## Redis: what lives there and how it's rebuilt

| Key | Type | Purpose | Rebuilt from | If lost |
|-----|------|---------|--------------|---------|
| `sched:due` | ZSET (source_id → next_fetch_at ms) | Fast due-index for the scheduler | `sources` (reconciler every 10 min, and at startup) | Scheduler falls back to the `sources_due` index until rebuilt |
| `rl:{host}` / `rl:cred:{provider}:{id}` | string (GCRA TAT) | Rate limiting | Nothing needed | Short burst up to `Burst` per key. Acceptable |
| `quota:{provider}:{cred}:{date}` | counter, TTL 48h | Daily quota | `SUM(fetch_runs.requests)` for the day | Rebuilt on first miss |
| `robots:{host}` | string, TTL 24h | robots.txt cache | Refetch | One extra request per host |
| `disc:seen:{domain}` | string, TTL 7d | Skip recently probed domains | `discovery_targets` | Some repeated probing |

**About Redis for scheduling.** At 50k sources, the Postgres partial index
`sources_due` answers "what's due" in well under a millisecond. The Redis ZSET
is an optimization that matters at much larger scale or very short tick
intervals. It is never the correctness boundary: the PG claim in T1 is. So M3
ships a Postgres-only scheduler and M5 adds the ZSET behind a benchmark.
If the numbers don't justify it, we keep it off and say so in the decision log.

## Bounded concurrency, context and shutdown

- Each worker pod runs a fixed pool (`FETCH_CONCURRENCY`, default 32) guarded
  by a semaphore. It pulls from NATS only when it has free slots, so
  `MaxAckPending` plus the slot count bound in-flight work at both levels.
- Every unit of work gets `ctx, cancel := context.WithTimeout(root, budget)`,
  where `budget` < lease TTL × max extensions. The context flows into HTTP
  requests, Redis calls and pgx queries. Nothing uses `context.Background()`
  below `main`.
- Shutdown on SIGTERM (`signal.NotifyContext`):
  1. Stop pulling new messages; `/readyz` → 503.
  2. Let in-flight runs finish for up to 20s (of a 30s grace period).
  3. Cancel the rest; each one runs T5 (back to `scheduled`) and Naks with no delay.
  4. Close NATS (drain), Redis, pgx pool. Exit.
- Goroutines that outlive a request (heartbeats, relay loop) are owned by an
  `errgroup` tied to the root context, so a panic or error in one stops the
  process cleanly instead of leaking.

## Failure scenarios

| # | Scenario | What happens | What protects us | Visible effect |
|---|----------|--------------|------------------|----------------|
| 1 | Fetcher `kill -9` mid-run | Lease stops being extended; NATS redelivers after AckWait; worker B reclaims with token+1 | Leases, redelivery, per-page commits | Run takes longer; pages already committed aren't redone wastefully (upserts no-op on unchanged hash) |
| 2 | Fetcher paused (GC/partition) past its lease, then resumes | Its next write fails the fence check | Fencing token + `FOR UPDATE` | Nothing; worker A logs `lease_lost` |
| 3 | Relay crashes after PubAck, before marking | Row re-published | JetStream dedupe window, idempotent consumers | Possibly one duplicate delivery, no duplicate effect |
| 4 | NATS cluster down for an hour | Outbox grows; scheduler keeps claiming but `active_run_id` caps one run per source; fetchers idle | Outbox, admission cap: scheduler pauses when unpublished outbox > threshold | Freshness drops; recovers automatically; no loss |
| 5 | `FETCH` stream full | Publish rejected (Discard New); rows back off | Backpressure into Postgres | Publish lag metric rises |
| 6 | Fetch task expires (24h max age) or is purged | Run stays `scheduled` | Reaper re-emits outbox task (up to 3×), then `abandoned` + clear `active_run_id` | Source fetched later than planned |
| 7 | Run claimed, NATS gives up (MaxDeliver) | Run stuck `running` with expired lease | Reaper → `abandoned`, clears `active_run_id`, source backoff | One missed cycle |
| 8 | Redis flushed / restarted empty | Due-index empty; limiter buckets reset | Rebuild from PG; scheduler PG fallback | Short burst within `Burst`; no data loss |
| 9 | Postgres failover (~30s) | All TXs fail | Handlers Nak with delay; relay retries; leases from DB clock | Pause, then catch-up |
| 10 | Provider returns `[]` for a 300-job board | `seen == 0` | Mass-close guard → `suspect_result`, no closes | Source flagged if it repeats |
| 11 | Provider API changes shape | Parse errors for every source of that provider | `parse` class, per-provider alert | Provider paused until fixed; postings stay as they were |
| 12 | Lever offset pagination shifts during a run (posting added between pages) | One posting skipped in this run | Hysteresis: needs 2 consecutive misses to close | At worst a one-interval delay in seeing a new posting |
| 13 | 429 storm from a provider | Many `rate_limited` runs | Retry-After, host limiter slowdown, scheduler admission | Longer effective interval for that provider |
| 14 | Provider returns 403 / CAPTCHA | `blocked` | Hard rule: no automatic retry, no evasion | Source `blocked`, alert, human decides |
| 15 | Poison message (bad JSON, bug in handler) | Fails every delivery | MaxDeliver → `dead_letters` + Term | DLQ count alert; `jobradar dlq replay` after fix |
| 16 | Duplicate `fetch.requested` for one run | Second claim matches no row | Conditional claim | Ack, no work |
| 17 | Two schedulers tick at once | `SKIP LOCKED` gives them disjoint sources | Row locks + `active_run_id` | None |
| 18 | Events arrive out of order (updated before created) | Consumer upserts; older version later ignored | `version` | None |
| 19 | Slug-guessed board belongs to a different company | Validator name/domain mismatch | Validation evidence, confidence thresholds, `needs_review` | Candidate `invalid` / reviewed |
| 20 | Incremental feed cursor advanced but postings TX failed | Can't happen: cursor is written in T4 with the last effects | Same-TX cursor | — |
| 21 | Retention deadline passes for aggregator postings | Retention job hard-deletes rows | `retain_until`, `posting.purged` event | Downstream deletes copies |
| 22 | Outbox table bloats (relay down for days) | Index on unpublished grows | Alert on oldest unpublished age; batched cleanup of published rows | — |

Each row becomes an automated test or a chaos experiment in the milestone
that introduces the mechanism (see the implementation plan).

## Trade-offs we're accepting

1. **At-least-once + idempotency instead of exactly-once.** More care in every
   handler, but honest semantics and no distributed transactions.
2. **Outbox polling latency** (≤ 500ms) and a table that churns, in exchange for
   never losing or inventing events.
3. **Close detection is delayed by one interval** (hysteresis). A closed job
   shows as open for up to ~1 hour longer. That's much better than closing live
   jobs on a flaky page.
4. **Per-page transactions** mean a crashed run can leave "some pages applied".
   Harmless, because only finalize closes anything.
5. **Thin tasks** cost one extra DB read per task, and guarantee workers act on
   current state.
6. **Events without descriptions** cost consumers a lookup when they need full
   text, and keep restricted content out of the 7-day stream.
7. **Resolver is asynchronous**: `job_id` lags `source_postings` by seconds. In
   exchange, identity rules can change and be re-run without refetching.
8. **NATS in addition to Postgres** is an extra system to run. Kept because
   fan-out, replay and lag-based autoscaling are real needs at the target scale,
   and because it's a learning goal. Correctness never depends on it.
9. **Provider policies in code** need a deploy to change, but they're reviewed
   and versioned like everything else that affects legal exposure.

## What we measure

Metrics (Prometheus, prefix `jobradar_`):

| Metric | Type | Labels | Why |
|--------|------|--------|-----|
| `outbox_unpublished` / `outbox_oldest_unpublished_seconds` | gauge | — | Relay health; first sign NATS is down |
| `relay_published_total` | counter | `subject_prefix`, `result` | Throughput, failures |
| `fetch_runs_total` | counter | `provider`, `state`, `error_class` | Provider health at a glance |
| `fetch_run_duration_seconds` | histogram | `provider` | Slow providers |
| `fetch_requests_total` | counter | `provider`, `status_code` | Politeness and quota use |
| `ratelimit_wait_seconds` | histogram | `host` | Are we capacity-bound? |
| `sources_overdue` | gauge | `provider` | Demand > capacity |
| `sources_by_status` | gauge | `provider`, `status` | Failing/blocked trends |
| `postings_events_total` | counter | `provider`, `type` | Created/updated/closed rates |
| `snapshot_guard_trips_total` | counter | `provider`, `reason` | Provider bugs vs real closes |
| `lease_lost_total` | counter | `service` | Fencing doing its job (should be rare) |
| NATS consumer `num_pending`, `num_redelivered`, `num_ack_pending` | gauge | `stream`, `consumer` | Lag (also KEDA's input) |
| `dead_letters_total` | counter | `consumer` | Poison messages |

Alerts (starting point): oldest unpublished outbox > 5 min; any `blocked`
transition; parse failures > 20% for a provider over 15 min; sources overdue >
10% for 30 min; dead letters > 0 in 1h; consumer pending growing for 30 min.
