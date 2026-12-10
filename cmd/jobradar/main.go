// Command jobradar is the operator CLI: one-off tasks that aren't services.
//
//	jobradar sources import <file>   import companies.yaml into companies + sources
//
// More subcommands arrive with their milestones (fetch, streams, dlq, ...).
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/kasyap1234/job-radar/internal/config"
	"github.com/kasyap1234/job-radar/internal/seed"
	"github.com/kasyap1234/job-radar/internal/store"
)

const usage = `usage: jobradar <command>

commands:
  sources import <file>   import a seed file (e.g. configs/companies.yaml)
`

var errUsage = errors.New("invalid usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()

	if errors.Is(err, errUsage) {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		slog.Error("jobradar failed", "err", err)
		os.Exit(1)
	}
}

// run holds the real main so it can return errors (os.Exit in main would skip
// deferred cleanup) and be called from tests.
func run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) >= 2 && args[0] == "sources" && args[1] == "import" {
		return sourcesImport(ctx, args[2:], stdout)
	}
	return errUsage
}

func sourcesImport(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errUsage
	}
	path := args[0]

	f, err := os.Open(path) //nolint:gosec // G304: the operator chooses which file to import
	if err != nil {
		return err
	}
	defer f.Close()

	entries, err := seed.Parse(f)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}

	dbURL, err := config.Required("DATABASE_URL")
	if err != nil {
		return err
	}
	pool, err := store.Open(ctx, dbURL, "jobradar")
	if err != nil {
		return err
	}
	defer pool.Close()

	res, err := seed.Import(ctx, pool, entries)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s: %d entries, %d sources created, %d already existed, %d companies created\n",
		path, len(entries), res.SourcesCreated, res.SourcesExisting, res.CompaniesCreated)
	return err
}
