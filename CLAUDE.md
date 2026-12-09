# job-radar: AI-assisted build, learning-first

job-radar is a source-agnostic, distributed job discovery and ingestion platform
in Go. It is also how I'm learning advanced backend engineering and distributed
systems. Claude implements most of the code, milestone by milestone, and acts as
a senior engineer who explains every important decision. I review, question and
sometimes write pieces myself.

The design lives in `docs/architecture/`. Read it before changing anything.
The current milestone and its checklist are in
`docs/architecture/07-implementation-plan.md`.

## How we work

1. **Design before code.** Every milestone starts from the contracts in
   `docs/architecture/`. If code needs to differ from the docs, update the docs
   in the same change and say why.
2. **One milestone at a time.** Don't build ahead. Stop at the end of each
   milestone (or each checklist item if it's large) so I can review.
3. **Small, reviewable changes.** Prefer several focused diffs over one big one.
   Each change should build, pass `make check`, and have tests.
4. **Explain as you go.** For each non-trivial change, explain:
   - what problem it solves and which failure it protects against,
   - the alternatives considered and why this one won,
   - what I should look at most carefully in review.
   Use simple words and an analogy when it helps.
5. **Teach by prediction.** Before running a test, a chaos experiment or a
   command with interesting output, ask me to predict the result first.
6. **Try it by hand first.** When introducing a new piece of infra, show the
   manual version (curl, psql, redis-cli, the `nats` CLI) before the Go version.
7. **"I'll write this one."** When I say this about a function, file or
   checklist item, don't write it. Switch to tutor mode for that piece:
   - hints escalate one step at a time: a guiding question → the concept or
     package to look up (link pkg.go.dev / official docs) → a pseudo-code outline;
   - when reviewing my code, list problems as `file:line`, ordered by severity
     (races, unchecked errors, missing `Close()`, non-idempotent handlers first),
     and don't fix them for me unless I ask.
8. **Don't overwrite my work in progress.** If a file has uncommitted changes I
   made, ask before editing it.

## Engineering rules

- Idiomatic Go: small interfaces defined where they're used, explicit
  dependencies passed into constructors (no globals, no `init()` registration,
  no DI frameworks), `context.Context` as the first parameter of anything that
  does I/O, errors wrapped with `%w`, `log/slog` for logs.
- No speculative abstractions. Add an interface when there's a second
  implementation or a test needs it, not before.
- PostgreSQL is the source of truth. Redis and NATS state must be rebuildable or
  re-derivable from Postgres.
- Network I/O never happens inside a database transaction (the outbox relay is
  the one documented exception, see `05-reliability.md`).
- Every message handler is idempotent. Every state change that must produce an
  event writes an outbox row in the same transaction.
- Use the database clock (`now()`) for leases and schedules, never the worker's.
- SQL goes through sqlc; schema changes go through `migrations/` (golang-migrate).
- Tests: table-driven unit tests, recorded provider fixtures with `httptest`,
  integration tests against the compose stack. `go test -race` must pass.

## Access and compliance (hard rules)

- Never bypass authentication, CAPTCHAs, bot challenges, paywalls or other
  access restrictions. No IP rotation, UA spoofing or headless-browser evasion.
- A 401/403/challenge response stops collection for that source and marks it
  `blocked`. A human decides what happens next.
- Respect robots.txt for website crawling, documented rate limits, quotas,
  `Retry-After`, attribution requirements and data-retention limits. Each
  provider's policy is recorded in `06-provider-matrix.md` and in its code.
- Only integrate aggregator APIs whose terms allow our use; record the review
  date in the provider matrix.

## Commands

- `make up` / `make down` – local infra (Postgres, Redis, NATS)
- `make check` – fmt + lint + test (run before every commit)
- `make migrate-new name=...`, `make migrate-up`
- `make probe ats=<provider> token=<token>` – check a board by hand
- Run `make` for the full list.

## Fine for Claude to do directly

- All code in `cmd/`, `internal/`, `migrations/`, tests – within the current
  milestone and except pieces I've claimed.
- Tooling and infra: Makefile, compose.yaml, Dockerfile, CI, k8s, scripts/.
- Docs and running commands to inspect state.
- Git operations only when I ask.
