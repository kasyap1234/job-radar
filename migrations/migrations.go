// Package migrations embeds the SQL migrations so Go code (today: the
// integration-test harness) can apply them without knowing where the
// repository lives on disk. The golang-migrate CLI reads the same files.
package migrations

import "embed"

// FS holds every *.sql file in this directory.
//
//go:embed *.sql
var FS embed.FS
