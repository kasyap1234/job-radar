// Command fetcher pulls job listings from Greenhouse / Lever / Ashby.
//
// TODO (you):
//   - Consume "fetch board" tasks from NATS (worker pool, bounded concurrency).
//   - Respect per-host rate limits (Redis).
//   - Fetch + normalise jobs (internal/ats), upsert into Postgres.
//   - For each job never seen before (Redis dedupe), publish "job found".
//   - Ack only after the work is durable; think about what a crash mid-way does.
package main
