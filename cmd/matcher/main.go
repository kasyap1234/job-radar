// Command matcher checks each new job against every user's saved filters.
//
// TODO (you):
//   - Consume "job found" events from NATS.
//   - Match against filters (keywords, location/remote, seniority, company).
//   - Publish one "notify user" message per match; never notify twice
//     for the same (user, job) pair.
package main
