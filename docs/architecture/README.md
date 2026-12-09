# Architecture

Design documents for job-radar. Read in order the first time.

| Doc | What's in it |
|-----|--------------|
| [00-repo-audit](00-repo-audit.md) | What existed before the redesign and what carries over |
| [01-overview](01-overview.md) | Goals, vocabulary, components, main flows, deployment, layout |
| [02-data-model](02-data-model.md) | Tables, constraints, indexes, state machines, key queries, retention |
| [03-contracts](03-contracts.md) | Normalized posting model, `Fetcher`/`Detector`/`Validator`, provider registry, access policy, collection modes |
| [04-messaging](04-messaging.md) | JetStream streams, subjects, event envelope and payloads, consumers, handler contract |
| [05-reliability](05-reliability.md) | Outbox, transaction boundaries, leases and fencing, retries, rate limits, Redis rebuild, failure scenarios, trade-offs, metrics |
| [06-provider-matrix](06-provider-matrix.md) | Per-provider access, pagination, limits, lifecycle, terms |
| [07-implementation-plan](07-implementation-plan.md) | Milestones M0–M11 with checklists and acceptance criteria |
| [08-decisions](08-decisions.md) | Decision log and open questions |

Diagrams are Mermaid and render on GitHub. If code and these docs disagree,
that's a bug in one of them: fix it in the same change.
