// Command notifier delivers alerts (Telegram / Discord / your webhook service).
//
// TODO (you):
//   - Consume "notify user" messages from NATS.
//   - Send via the user's channel; retry with backoff, give up to a DLQ.
//   - Record what was sent in Postgres.
package main
