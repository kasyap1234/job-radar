# 00 — Repository audit (2026-12-09)

What exists, what carries over, and what changes. Nothing was deleted or
modified in code during M0.

## Current state

- `go build ./...` **fails**: `cmd/fetcher`, `cmd/matcher`, `cmd/notifier`,
  `cmd/scheduler` have no `func main`, and `cmd/api/main.go:15` declares
  `config` without using it (it also shadows the imported `config` package).
  CI is red until M1 fixes the layout.
- `go test ./internal/ats` passes.
- Uncommitted work in progress: `internal/ats/job.go` (`FetchedAt` changed to a
  value) and `internal/ats/greenhouse.go` (new, partial).

## Keep as is

| Path | Why |
|------|-----|
| `compose.yaml` | Postgres 18, Redis 8 (AOF), NATS with JetStream and monitoring, health-gated, profiles for tools/app. M4 adds the new services, M9 adds OTel collector/Prometheus/Grafana. |
| `Makefile` | Good structure and pinned tools. Add `sqlc`, `test-integration`, `streams` targets; update `SERVICES`. |
| `.golangci.yml` | Already enables `bodyclose`, `noctx`, `errorlint`, `rowserrcheck`, `sqlclosecheck`, `contextcheck`, which are exactly the linters this design leans on. |
| `.github/workflows/ci.yml` | Add Postgres/NATS service containers and integration tests in M1. |
| `deploy/docker/Dockerfile` | One image per service via `SERVICE` build arg, distroless, non-root. Fits the new binaries unchanged. |
| `.air.toml`, `.editorconfig`, `.env.example` | Fine. `.env.example` gains new settings per milestone. |
| `migrations/` + golang-migrate | Kept (D18). `000001_init` is still empty, so the new schema starts there. |

## Reuse with changes

| Path | Becomes | Changes |
|------|---------|---------|
| `internal/config/config.go` | `internal/config` | Pattern is good (fail fast, `LookupEnv`, no globals). `COMPANIES_FILE` shouldn't be required by every service. Split into shared + per-service settings. |
| `internal/ats/provider.go` (+ tests) | `internal/source.Registry` keys | A closed `Provider` enum can't scale to dozens of providers defined in their own packages. `ParseProvider`'s trim + lower-case behaviour (and its tests) move to registry lookup / locator normalization. |
| `internal/ats/job.go` | `internal/posting.Posting` | Same idea, generalized: `Locations []Location` instead of one string, workplace/employment types, compensation, `ValidThrough`, `Raw`. `Provider`/`BoardToken`/`FetchedAt` move to the source and fetch-run level (they describe *where/when* we fetched, not the posting). |
| `internal/ats/greenhouse.go` (WIP) | `internal/provider/greenhouse` | Greenhouse's `location` is `{"name": "..."}`, so the empty `Location` struct needs a `Name` field; the response wrapper has `jobs` and `meta.total`. `id` is an integer and becomes the `ExternalID` string. |
| `configs/companies.yaml` | Seed for `jobradar sources import` (M1) and `discovery import` (M7) | Same file format. Becomes input, not runtime config. |
| `scripts/probe-board.sh` | Still the manual "try it by hand" tool | Gains providers as they're added (M6). |

## Replace / defer

| Path | Plan |
|------|------|
| `cmd/scheduler`, `cmd/fetcher` | Rewritten as described in 01-overview (M3/M4). |
| `cmd/api`, `cmd/matcher`, `cmd/notifier` | Downstream product, deferred to M11. Either give them a minimal `main` in M1 so the build is green, or remove them until M11 (open question 2 in 08-decisions). |
| `internal/cache`, `internal/queue`, `internal/store`, `internal/match`, `internal/notify` (empty) | Replaced by the target layout (`ratelimit`, `queue`, `store`, …). `match`/`notify` wait for M11. |
| README "Roadmap v1–v5" | Replaced by milestones M0–M11. The product ideas from v2/v4/v5 (Telegram bot, enrichment, public feeds) are kept as M11+ follow-ups. |
