# job-radar

Watches startup job boards (Greenhouse, Lever, Ashby) and alerts you on
Telegram/Discord within minutes of a new matching job being posted.

The goal: a public, Telegram-first job radar. Get a message within minutes of a
startup posting a job that fits you, filtered on the things big job sites filter
badly: remote-and-open-to-your-country, visa sponsorship, tech stack, salary
listed. It also surfaces hiring signals (a company opening or closing many roles
at once).

Built with **Go**, **Postgres**, **Redis**, **NATS JetStream** and **Kubernetes**.
Each technology is brought in when the product actually needs it (see the
[roadmap](#roadmap)).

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

## Roadmap

Each version adds a product feature, and that feature is the reason to bring in
the next piece of the stack. Add one thing at a time and don't move on until
the current step feels boring. After each step, write a short note on what
broke and why.

### v1 — Personal (30 boards, one user)

1. **Plain Go.** `internal/ats` clients for the three providers, normalised into one
   `Job` type. A single program that fetches every board in `companies.yaml` and
   prints new jobs. Table-driven tests with recorded JSON responses (`httptest`).
2. **Postgres.** Write the `000001_init` migration, store jobs, detect new / removed
   jobs (`INSERT ... ON CONFLICT ... RETURNING (xmax = 0)`). Handle the first fetch
   of a board as a baseline so it doesn't alert on every existing job.
3. **Redis.** Due-boards sorted set with jitter, per-host rate limiting, optional
   seen-job cache (Postgres stays the source of truth).
4. **NATS JetStream.** Split into scheduler → fetcher → matcher → notifier.
   Ack only after the work is durable; idempotent consumers; `Nats-Msg-Id` dedupe;
   retries with backoff and a dead-letter stream. Fix the "crash between upsert
   and publish" gap (outbox or `published_at`).
5. **Notifications + api.** Telegram/Discord senders, users and filters,
   `/healthz`, `/readyz`, graceful shutdown, Prometheus `/metrics` on every service.

*Done when:* an alert reaches your phone within ~5 minutes of a posting, and
`kill -9` on any service loses nothing and duplicates nothing.

### v2 — Friends (multi-user)

- Telegram bot as the UI: `/start`, `/addfilter`, `/filters`, `/digest daily|instant`.
- Users and filters belong to a Telegram chat; per-user isolation in every query.
- Daily digest mode (scheduled batch, not just instant alerts).
- New filter → optional backfill against jobs already in Postgres.

*Tech it forces:* multi-tenancy, API design, notifier idempotency that other
people will notice when it's wrong.

### v3 — Discovery (thousands of boards)

- New `discovery` pipeline: import startup lists (e.g. public company directories),
  guess board tokens, probe Greenhouse / Lever / Ashby, keep the ones that respond.
- Grow from ~30 to 3,000–10,000 boards (≈ 30+ fetches/second at a 5-minute interval).
- **Kubernetes** (`deploy/k8s`): a Deployment per service, liveness/readiness probes,
  ConfigMap for companies, Secrets for tokens, a migration Job, PodDisruptionBudgets,
  resource limits. **KEDA** scales fetchers on JetStream consumer lag. Scheduler
  becomes a singleton via Lease-based leader election (or a Postgres advisory lock).
- Load test with a fake ATS server, kill pods and NATS, write up what broke.

*Tech it forces:* this is where Redis rate limiting, durable queues, horizontal
scaling and Kubernetes stop being optional.

### v4 — Enrichment (smarter filters)

- New `enricher` service between fetcher and matcher: extract seniority, tech stack,
  salary range, remote eligibility (which countries), visa sponsorship. Rules and
  regex first, an LLM only for what rules can't handle.
- Postgres full-text search (`tsvector`, `pg_trgm`), JSONB for extracted fields;
  optional **pgvector** to match jobs against a résumé.

*Tech it forces:* a slow, expensive, rate-limited stage with its own stream,
`MaxAckPending` backpressure, cost control, KEDA scale-to-zero.

### v5 — Public data

- Public read API and RSS/JSON feeds per filter (link to the original posting;
  don't rehost full descriptions).
- Hiring-signal dashboard: roles opened/closed per company per week.
- Redis response caching and per-API-key rate limiting; Postgres partitioning of
  `jobs` by month; materialized views for trend stats; HPA on the api; Ingress +
  TLS (cert-manager); a real deploy on a small cloud cluster.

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
deploy/k8s              Kubernetes manifests (roadmap v3)
scripts/                dev helpers
```
