// Command scheduler decides which job boards are due for a check.
//
// TODO (you):
//   - Seed boards from configs/companies.yaml into Postgres/Redis.
//   - Keep a Redis sorted set of boards keyed by next-check time.
//   - Every tick: pop the due boards, publish a "fetch board" task to NATS,
//     and push their next-check time forward (with jitter, so they don't
//     all fire at once).
package main
