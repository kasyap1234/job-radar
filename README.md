# job-radar

Watches startup job boards (Greenhouse, Lever, Ashby) and alerts you on
Telegram/Discord within minutes of a new matching job being posted.

Built with **Go**, **Postgres**, **Redis**, **NATS JetStream** and **Kubernetes**.

## Architecture

```
                 configs/companies.yaml
                          │
                          ▼
┌───────────┐  "fetch board"  ┌──────────┐  "job found"  ┌─────────┐  "notify user"  ┌──────────┐
│ scheduler │ ──────────────► │ fetcher  │ ────────────► │ matcher │ ──────────────► │ notifier │ ──► Telegram / Discord
└───────────┘      NATS       └──────────┘     NATS      └─────────┘      NATS       └──────────┘
      │                         │      │                     │                            │
      ▼                         ▼      ▼                     ▼                            ▼
   Redis                     Redis   Postgres             Postgres                     Postgres
 (due-boards               (dedupe,  (jobs)              (filters)                  (sent alerts)
  sorted set)              rate lim)

┌─────┐
│ api │  users, filters, companies, recent matches  ──► Postgres / Redis
└─────┘
```

| Service     | Job |
|-------------|-----|
| `api`       | HTTP API for users, saved filters and watched companies |
| `scheduler` | Decides which boards are due a check; publishes fetch tasks |
| `fetcher`   | Calls the ATS APIs, stores jobs, publishes the ones never seen before |
| `matcher`   | Matches new jobs against every user's filters |
| `notifier`  | Sends alerts, retries with backoff, dead-letters failures |

## Quick start

Requires Go 1.27+, Docker with Compose, `make`, `curl`, `jq`.

```bash
make setup        # creates .env, installs dev tools into ./bin
make up           # starts Postgres, Redis, NATS (waits until healthy)
make ui           # optional: pgweb + NATS monitor in the browser
make migrate-up   # apply migrations (once you've written them)
make dev svc=fetcher   # run a service with hot reload
```

Run `make` with no arguments to see every target.

## Dev tools (installed into `./bin`, versions pinned in the Makefile)

| Tool | Used by |
|------|---------|
| golangci-lint | `make lint`, `make fmt` (config: `.golangci.yml`) |
| air | `make dev svc=<name>` hot reload (config: `.air.toml`) |
| migrate | `make migrate-new name=...`, `make migrate-up`, `make migrate-down` |
| govulncheck | `make vuln` |

## Local endpoints

| What | Where |
|------|-------|
| Postgres | `localhost:5433` (user/pass/db: `radar`) — or `make psql` |
| Redis | `localhost:6379` — or `make redis-cli` |
| NATS | `nats://localhost:4222` — `make nats` opens a shell with the `nats` CLI |
| NATS monitoring | http://localhost:8222 |
| pgweb | http://localhost:8081 (`make ui`) |
| api | http://localhost:8080 |

## Data sources

All three ATS providers publish public, unauthenticated JSON job board APIs:

| ATS | Endpoint |
|-----|----------|
| Greenhouse | `https://boards-api.greenhouse.io/v1/boards/<token>/jobs` (`?content=true` for descriptions) |
| Lever | `https://api.lever.co/v0/postings/<token>?mode=json` |
| Ashby | `https://api.ashbyhq.com/posting-api/job-board/<token>` |

Add a company: `make probe ats=ashby token=linear`, then copy the printed line
into `configs/companies.yaml`.

Be polite: poll each board every few minutes at most and send a clear User-Agent.

## Build plan

Add one technology at a time; don't move on until the current step feels boring.

1. **Plain Go.** `internal/ats` clients for the three providers, normalised into one
   `Job` type. A single program that fetches every board in `companies.yaml` and
   prints new jobs. Table-driven tests with recorded JSON responses.
2. **Postgres.** Write `000001_init` migration, store jobs, detect new / removed jobs.
3. **Redis.** Due-boards sorted set, seen-job dedupe, per-host rate limiting.
4. **NATS JetStream.** Split into scheduler → fetcher → matcher → notifier.
   Ack after the work is durable; add retries and a dead-letter subject.
5. **Notifications + api.** Telegram/Discord, users and filters.
6. **Kubernetes** (`deploy/k8s`). Deployments, probes, ConfigMap for companies,
   KEDA scaling fetchers on queue depth. Load test, kill pods, write up what broke.

## Layout

```
cmd/<service>/main.go   entrypoints (one per service)
internal/ats            Greenhouse / Lever / Ashby clients
internal/config         env config loading
internal/store          Postgres access
internal/cache          Redis: schedule, dedupe, rate limits
internal/queue          NATS JetStream publish / consume
internal/match          filter matching
internal/notify         Telegram / Discord senders
migrations/             SQL migrations (golang-migrate)
configs/                companies.yaml
deploy/docker           Dockerfile (one image per service via SERVICE build arg)
deploy/k8s              Kubernetes manifests (phase 6)
scripts/                dev helpers
```
