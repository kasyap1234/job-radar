# 04 — Messaging: NATS JetStream streams, subjects, events and consumers

NATS carries two different things, and they get different streams:

- **Tasks** — "please do X" (fetch this run, detect this target). Exactly one
  worker should handle each. Once handled, the message is useless.
  → `WorkQueue` retention: the message is deleted when acked.
- **Events** — "X happened" (posting created, source promoted). Any number of
  consumers may care, including ones that don't exist yet.
  → `Limits` retention: kept for a fixed time, each consumer tracks its own position.

Every message is published by the **outbox relay** from a row written in the
same Postgres transaction as the state change. Services never publish
directly. That's what makes "the DB changed but the message was lost" (and the
reverse) impossible. See [05-reliability](05-reliability.md#the-outbox-pattern).

## Streams

| Stream | Subjects | Retention | Max age | Discard | Dedupe window | Replicas (prod) | Purpose |
|--------|----------|-----------|---------|---------|---------------|-----------------|---------|
| `FETCH` | `fetch.requested.*` | WorkQueue | 24h | **New** (with `max_msgs` cap) | 10m | 3 | Fetch-run tasks |
| `DISCOVERY` | `discovery.detect.requested`, `discovery.validate.requested` | WorkQueue | 7d | New | 10m | 3 | Discovery tasks |
| `CONTROL` | `source.>`, `discovery.target.>`, `discovery.candidate.>`, `fetch.completed.*` | Limits | 7d | Old | 10m | 3 | Low-volume lifecycle events |
| `POSTINGS` | `posting.>`, `job.>` | Limits | 7d | Old | 10m | 3 | High-volume data events |

Why these choices:

- **Discard New on task streams.** When `FETCH` is full, the publish fails, the
  outbox row stays unpublished and the relay retries later. Backpressure ends
  up in Postgres, where nothing is lost. Discard Old would silently drop the
  oldest tasks.
- **24h max age on `FETCH`.** A fetch task older than a day is stale. The
  scheduler's reaper notices runs that never started and re-emits or
  abandons them, so expiry never loses work.
- **Separate `POSTINGS` from `CONTROL`.** Different volume (100× difference),
  different consumers. A burst of posting events must not delay a
  `discovery.candidate.validated` event the coordinator is waiting for.
- **Dedupe window 10 minutes.** The relay re-publishes after a crash between
  `PubAck` and marking the row published. The window only needs to cover relay
  restart time. Longer windows cost memory per stream. Duplicates that slip
  past the window are handled by idempotent consumers anyway.
- **Replicas 3 in production, 1 locally.** R3 survives one NATS node loss
  without losing acknowledged messages.

Stream and consumer configs live in code (`internal/queue/streams.go`) and are
applied by `jobradar streams apply` (idempotent create-or-update) in a
pre-deploy Job. Services check the config at startup and refuse to run if it
drifted, rather than silently "fixing" production.

## Subject naming

```
<domain>.<event-or-task>.<qualifier>

fetch.requested.greenhouse          task, qualified by provider
fetch.completed.greenhouse          event
posting.created.greenhouse          event, qualified by provider
posting.closed.adzuna
job.created                         canonical events are provider-free
source.created
source.status_changed
discovery.detect.requested
discovery.candidate.validated
```

The provider as the last token lets a consumer filter
(`fetch.requested.adzuna`), lets ops see per-provider rates in NATS monitoring
without decoding payloads, and lets us split fetchers by provider class later
without changing producers.

## Envelope

All payloads are JSON with the same envelope (a small subset of CloudEvents):

```json
{
  "id": "01939d5e-8a2b-7c3e-9f10-2b5a6c7d8e9f",
  "type": "posting.created",
  "schema_version": 1,
  "occurred_at": "2026-12-09T10:15:02.123Z",
  "producer": "fetcher",
  "aggregate": { "type": "source_posting", "id": "48211", "version": 1 },
  "data": { }
}
```

Headers on every message:

| Header | Value |
|--------|-------|
| `Nats-Msg-Id` | `outbox.id` (= envelope `id`) — JetStream dedupe key |
| `traceparent`, `tracestate` | W3C trace context captured when the outbox row was written |
| `Content-Type` | `application/json` |
| `Jr-Event-Type` | envelope `type` (lets consumers route without decoding) |
| `Jr-Schema-Version` | envelope `schema_version` |

Go types for every payload live in `internal/events`, with golden-file tests
so an accidental field rename fails CI.

### Schema evolution rules

1. Adding an optional field: same `schema_version`.
2. Removing/renaming a field or changing its meaning: new `schema_version`.
   Producers publish both versions (or consumers handle both) until every
   consumer has moved over.
3. Consumers ignore unknown fields (Go's `encoding/json` does by default; never
   use `DisallowUnknownFields` on event decoding).
4. `type` strings are never reused for a different meaning.

## Payloads

### Tasks

Tasks are **thin**: an ID and nothing that might be stale. The worker reloads
current state from Postgres, because between publish and delivery a source may
have been paused, retired or already fetched.

```jsonc
// fetch.requested.<provider>         stream FETCH
{ "run_id": 9182736, "source_id": 4411, "provider": "greenhouse",
  "trigger": "schedule", "scheduled_at": "2026-12-09T10:15:00Z" }

// discovery.detect.requested         stream DISCOVERY
{ "target_id": 1201 }

// discovery.validate.requested       stream DISCOVERY
{ "candidate_id": 77801 }
```

### Control events

```jsonc
// fetch.completed.<provider>
{ "run_id": 9182736, "source_id": 4411, "state": "succeeded",
  "complete": true, "not_modified": false, "requests": 1,
  "counts": { "seen": 312, "created": 3, "updated": 5, "reopened": 0, "closed": 2 },
  "error_class": null, "duration_ms": 842 }

// discovery.candidate.detected
{ "candidate_id": 77801, "target_id": 1201, "provider": "ashby",
  "locator_key": "linear", "detector": "ats-link", "confidence": 80 }

// discovery.candidate.validated
{ "candidate_id": 77801, "valid": true, "reason": "ok",
  "confidence": 92, "job_count": 41 }

// discovery.target.completed
{ "target_id": 1201, "state": "detected", "candidates": 2 }

// source.created
{ "source_id": 4411, "provider": "ashby", "kind": "ats_board", "mode": "snapshot",
  "company_id": 88, "locator_key": "linear", "origin": "discovery", "candidate_id": 77801 }

// source.status_changed
{ "source_id": 4411, "from": "active", "to": "blocked", "reason": "http_403" }
```

### Posting events (`POSTINGS`)

**Fat enough** to act on without a database lookup for the common case
(matching, alerting), but **without descriptions**. Descriptions are large
(up to ~100 KB), some providers forbid redistributing them, and putting them in
a 7-day stream copies restricted data into a second store with its own
retention. Consumers that need the description read it from Postgres (or the
API) by `source_posting_id`.

```jsonc
// posting.created.<provider> | posting.updated.<provider> | posting.reopened.<provider>
{
  "source_posting_id": 48211,
  "source_id": 4411,
  "provider": "greenhouse",
  "external_id": "7012345",
  "version": 3,                       // same as aggregate.version; consumers drop older versions
  "company_id": 88,
  "company_name": "Stripe",
  "title": "Senior Backend Engineer, Payments",
  "locations": [{ "raw": "Remote - Europe", "country": "", "remote": true }],
  "workplace_type": "remote",
  "employment_type": "full_time",
  "department": "Engineering",
  "url": "https://stripe.com/jobs/listing/...",
  "apply_url": "https://...",
  "posted_at": "2026-12-08T00:00:00Z",
  "compensation": { "currency": "EUR", "min": 90000, "max": 120000, "period": "year" },
  "attribution": null,                // or { "text": "Jobs by Adzuna", "link_back": true }
  "changed_fields": ["title"]         // updated only
}

// posting.closed.<provider>
{ "source_posting_id": 48211, "source_id": 4411, "provider": "greenhouse",
  "external_id": "7012345", "version": 4,
  "close_reason": "missing_from_snapshot", "closed_at": "2026-12-09T11:15:00Z" }

// posting.purged.<provider>   — retention deletion; downstream copies MUST be deleted too
{ "source_posting_id": 48211, "source_id": 4411, "provider": "adzuna", "reason": "retention" }
```

### Job events (M8)

```jsonc
// job.created | job.updated | job.closed | job.reopened
{ "job_id": 5521, "version": 2, "company_id": 88, "title": "Senior Backend Engineer, Payments",
  "location_key": "remote:eu", "status": "open", "primary_posting_id": 48211,
  "posting_ids": [48211, 90311] }
```

## Consumers

All consumers are **durable pull consumers with explicit ack**. Pull (not
push) because workers decide how much they can take: a worker pulls only as
many messages as it has free slots in its semaphore, which is how bounded
concurrency and backpressure fit together.

| Consumer | Stream | Filter | Ack wait | Max deliver | Retry delays (Nak) | Max ack pending | Service | Responsibility |
|----------|--------|--------|----------|-------------|--------------------------|-----------------|---------|----------------|
| `fetcher` | FETCH | `fetch.requested.*` | 2m (heartbeat `InProgress` every 30s) | 5 | 1m, 5m, 15m, 30m | 512 | fetcher | Claim run, fetch, persist, finalize |
| `discovery-detect` | DISCOVERY | `discovery.detect.requested` | 1m | 5 | 1m, 5m, 30m, 2h | 256 | discovery-worker | Fetch target docs, run detectors, store candidates |
| `discovery-validate` | DISCOVERY | `discovery.validate.requested` | 1m | 5 | 1m, 5m, 30m, 2h | 256 | discovery-worker | Probe candidate, store validation |
| `coordinator` | CONTROL | `discovery.candidate.>`, `discovery.target.>` | 30s | 10 | 10s, 1m, 5m | 64 | discovery-coordinator | Request validation, apply promotion policy, create sources |
| `resolver` | POSTINGS | `posting.>` | 30s | 10 | 10s, 1m, 5m | 1024 | resolver (M8) | Link postings to canonical jobs, emit `job.*` |
| `matcher` | POSTINGS | `job.>` | 30s | 10 | 10s, 1m, 5m | 1024 | matcher (M11) | Match jobs against user filters |
| `ops-metrics` | CONTROL | `fetch.completed.*` | 30s | 3 | — | 256 | (optional) | Aggregate per-provider health; can be replaced by Prometheus alone |

Notes:

- On a WorkQueue stream, consumers' filters must not overlap. `discovery-detect`
  and `discovery-validate` are two consumers on one stream with disjoint
  filters, which is allowed and lets them scale and back off independently.
- `fetcher` can later be split into `fetcher-ats` and `fetcher-aggregator`
  using multiple filter subjects, so a slow aggregator quota can't starve
  ATS fetching. Not needed until measurements show it.
- Retry delays are applied by the handler with `Nak(delay)` based on
  `NumDelivered`, not with the consumer's `BackOff` option. `BackOff` replaces
  `AckWait` with its schedule, which would mix up "how long may one attempt
  take" with "how long to wait before retrying". Keeping them separate is
  easier to reason about.
- `MaxAckPending` is the global in-flight cap across all replicas of a
  consumer. With `fetcher` at 512 and 16 pods × 32 slots, pods never pull
  more than they can run.

### Handler contract

Every handler follows the same shape (implemented once in `internal/queue`):

```
1. Decode envelope. Malformed → dead_letters + Term (retrying can't fix it).
2. Extract trace context from headers; start a span; ctx with timeout < AckWait.
3. Do the work. For handlers whose effects aren't naturally idempotent:
     BEGIN
       INSERT INTO processed_messages (consumer, message_id) ON CONFLICT DO NOTHING
       -- 0 rows → already processed → COMMIT, Ack, return
       ...side effects...
     COMMIT
4. Success           → Ack (AckSync for tasks: wait for the server to confirm, so a lost ack
                        is noticed instead of turning into a surprise redelivery).
   Transient error   → Nak with delay = backoff(NumDelivered).
   Permanent error   → dead_letters row + Term.
   Last delivery and still failing (NumDelivered == MaxDeliver) → dead_letters + Term.
5. Long work         → call msg.InProgress() on a ticker (resets AckWait).
```

Naturally idempotent handlers (no inbox needed) rely on state checks instead:

- **fetcher** — the run claim is conditional (`state='scheduled'` or expired
  lease). A duplicate task for a finished run claims nothing → Ack.
- **coordinator** — every transition is a conditional update from an expected
  state (`UPDATE ... WHERE state = 'detected'`). A replayed event finds the
  row already moved on → Ack.
- **resolver** — writes are upserts keyed by fingerprint plus
  `WHERE version < $event_version`, so replays and out-of-order deliveries are
  no-ops.

## Ordering

JetStream keeps order within a stream, but end-to-end order is **not
guaranteed**: several relays publish concurrently, redeliveries arrive late,
and several consumer replicas process in parallel. So:

- Every event about an aggregate carries its `version`.
- Consumers that maintain state keep the last version they applied and
  ignore anything `<=` it.
- Nothing relies on `posting.created` arriving before `posting.updated`.
  An `updated` for an unknown posting is treated as an upsert.

## Try it by hand first (M4)

Before writing the Go code, do this with the `nats` CLI (`make nats`):

```bash
nats stream add FETCH --subjects 'fetch.requested.*' --retention work --discard new \
  --max-age 24h --dupe-window 10m --storage file --replicas 1 --defaults
nats consumer add FETCH fetcher --pull --ack explicit --max-deliver 5 --wait 2m --defaults
nats pub fetch.requested.greenhouse '{"run_id":1}' -H Nats-Msg-Id:abc
nats pub fetch.requested.greenhouse '{"run_id":1}' -H Nats-Msg-Id:abc   # predict: how many messages now?
nats consumer next FETCH fetcher --no-ack                               # then wait 2m and run it again
```
