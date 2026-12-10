# job-radar

A source-agnostic, distributed job discovery and ingestion platform in Go.

job-radar finds where companies publish jobs (ATS boards, careers sites with
JSON-LD, RSS/XML feeds, authorized aggregator APIs), keeps a durable list of
those sources, and collects their postings on a schedule with correct
open/changed/closed lifecycle tracking, provenance and per-provider access
policies. Alerts, matching and a public API are downstream consumers of its
events.

Built with **Go**, **PostgreSQL** (pgx, sqlc, migrations), **Redis**,
**NATS JetStream**, **Kubernetes + KEDA**, and **Prometheus / Grafana /
OpenTelemetry**. It's also a learning project for backend engineering and
distributed systems, built milestone by milestone (see [Roadmap](#roadmap)).

## Architecture

Full design: [docs/architecture](docs/architecture/README.md).

```mermaid
flowchart LR
    seeds[seed lists] --> coord[discovery-coordinator]
    coord <--> dw[discovery-worker ×N]
    coord -- promotes --> src[(sources)]
    sched[scheduler] -- due sources --> runs[(fetch_runs)]
    runs --> f[fetcher ×N]
    f -- postings --> sp[(source_postings)]
    sp --> res[resolver] --> jobs[(jobs)]
    relay[outbox-relay] -- events/tasks --> nats{{NATS JetStream}}
    nats --> dw & f & res & coord
    jobs -. job events .-> downstream[matcher / notifier / api]
```

| Service | Job |
|---------|-----|
| `discovery-coordinator` | Imports seed companies, drives the discovery state machine, promotes validated candidates to sources |
| `discovery-worker` | Fetches a company's pages, runs detectors, validates candidate sources against provider APIs |
| `scheduler` | Claims due sources, creates fetch runs, reaps stuck runs |
| `fetcher` | Fetches a source under a lease, persists postings, applies lifecycle rules |
| `outbox-relay` | Publishes outbox rows to JetStream |
| `resolver` | Links source postings to canonical cross-source jobs |

Postgres is the source of truth. Every state change that others need to know
about writes an outbox row in the same transaction; NATS carries tasks and
events at-least-once; every consumer is idempotent; Redis holds only
rebuildable state (rate limits, quotas, caches, a scheduling index).

## Quick start

Requires Go 1.27+, Docker with Compose, `make`, `curl`, `jq`.

```bash
make setup        # creates .env, installs dev tools into ./bin
make up           # starts Postgres, Redis, NATS (waits until healthy)
make ui           # optional: pgweb + NATS monitor in the browser
make migrate-up   # apply migrations
make import-sources    # load configs/companies.yaml into sources (safe to repeat)
make test-integration  # unit + integration tests against the compose Postgres
```

Run `make` with no arguments to see every target.

## Dev tools (installed into `./bin`, versions pinned in the Makefile)

| Tool | Used by |
|------|---------|
| golangci-lint | `make lint`, `make fmt` (config: `.golangci.yml`) |
| air | `make dev svc=<name>` hot reload (config: `.air.toml`) |
| migrate | `make migrate-new name=...`, `make migrate-up`, `make migrate-down` |
| sqlc | `make sqlc`, `make sqlc-check` (config: `sqlc.yaml`) |
| govulncheck | `make vuln` |

## Local endpoints

| What | Where |
|------|-------|
| Postgres | `localhost:5433` (user/pass/db: `radar`) — or `make psql` |
| Redis | `localhost:6379` — or `make redis-cli` |
| NATS | `nats://localhost:4222` — `make nats` opens a shell with the `nats` CLI |
| NATS monitoring | http://localhost:8222 |
| pgweb | http://localhost:8081 (`make ui`) |

## Data sources

Supported and planned providers, their access requirements, pagination, rate
limits and lifecycle semantics are in the
[provider capability matrix](docs/architecture/06-provider-matrix.md).

Ground rules: only documented/public or properly authorized APIs, polite rate
limits per host, robots.txt for website crawling, attribution and retention as
each provider requires, and **never** bypassing authentication, CAPTCHAs or
other access restrictions.

Check a board by hand: `make probe ats=ashby token=linear`.

## Roadmap

Details, checklists and acceptance criteria:
[implementation plan](docs/architecture/07-implementation-plan.md).
Each milestone adds one new idea and ends with something that runs.

| # | Milestone | What you get | Learns |
|---|-----------|--------------|--------|
| M0 | Architecture and contracts | These docs, reviewed | Design before code, failure-first thinking |
| M1 | Foundations | Schema, sqlc, slog/metrics, polite HTTP client, integration tests, source import | pgx, sqlc, migrations |
| M2 | Provider framework | Greenhouse, Lever, Ashby fetchers behind one contract; `jobradar fetch` | Interfaces at real seams, fixtures |
| M3 | Durable ingestion on Postgres | Scheduler + fetcher in one process with runs, leases, lifecycle | Leases, fencing tokens, snapshot semantics |
| M4 | Outbox + JetStream | Separate services, events, DLQ, chaos script | Outbox, at-least-once, idempotency |
| M5 | Redis | Distributed rate limits, quotas, due-index (if the benchmark says so) | GCRA, rebuildable state |
| M6 | More providers and modes | SmartRecruiters, Personio, RSS, JSON-LD, one keyed aggregator | Incremental/search semantics, attribution, retention |
| M7 | Discovery | Find sources from company domains | State machines, detectors/validators |
| M8 | Canonical identity | Cross-source jobs | Entity resolution, versioned projections |
| M9 | Observability | Traces across NATS, dashboards, alerts, SLOs | OpenTelemetry, SLOs |
| M10 | Production | Kubernetes, KEDA, partitioning, load and chaos tests | Running it for real |
| M11 | Product layer | Matching and Telegram/Discord alerts | Downstream consumers |

## Layout

```
cmd/<service>/main.go   one binary per service (+ jobradar operator CLI)
internal/posting        normalized posting model
internal/source         sources, collection modes, access policy, provider registry
internal/provider/...   one package per provider (greenhouse, lever, ashby, rss, jsonld, …)
internal/discovery      targets, candidates, detectors, validators
internal/fetch          fetch-run orchestration and lifecycle rules
internal/schedule       due-source claiming, intervals, backoff
internal/outbox         outbox writes + relay
internal/queue          JetStream streams, consumers, handler runner
internal/store          pgx + sqlc
internal/ratelimit      Redis GCRA limiter, quotas
internal/httpx          polite HTTP client
internal/telemetry      logging, metrics, tracing
internal/config         env config
migrations/             SQL migrations (golang-migrate; also the sqlc schema)
configs/                seed lists (companies.yaml)
deploy/docker           Dockerfile (one image per service via SERVICE build arg)
deploy/k8s              Kubernetes manifests (M10)
docs/architecture       design docs
scripts/                dev helpers
```
