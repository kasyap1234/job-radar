// Command api is the HTTP API users talk to.
//
// TODO (you):
//   - Load config (internal/config), connect to Postgres + Redis.
//   - Routes: /healthz, /readyz, users, saved filters, companies to watch,
//     "recent matches for me".
//   - Graceful shutdown on SIGTERM (signal.NotifyContext + server.Shutdown).
package main

import (
	config "github.com/kasyap1234/job-radar/internal/config"
)

func main() {
	config, err := config.NewConfig()
	if err != nil {
		panic(err)
	}
	DatabaseURL := config.DatabaseURL
	RedisAddr := config.RedisAddr
	NATSURL := config.NATSURL
	CompaniesFile := config.CompaniesFile
	LogLevel := config.LogLevel

}
