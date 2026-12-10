// Package storetest gives integration tests a fresh, fully migrated Postgres
// database each.
//
// How it works: the first test builds a template database by applying every
// migrations/*.up.sql file. Each test then gets its own copy with
// CREATE DATABASE ... TEMPLATE, which is a file copy inside Postgres and takes
// milliseconds, so tests never share rows and can run in parallel.
//
// The template's name contains a hash of the migration files, so changing a
// migration automatically builds a new template.
//
// Tests that use this package carry the "integration" build tag and run with
// `make test-integration` against the compose Postgres (DATABASE_URL).
package storetest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kasyap1234/job-radar/internal/store"
	"github.com/kasyap1234/job-radar/migrations"
)

// templateLockKey serializes template creation across test binaries:
// `go test ./...` runs packages as parallel processes.
const templateLockKey = 7_318_004_211

// New returns a pool connected to a new database with the current schema.
// The database is dropped when the test finishes.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()

	adminURL := os.Getenv("DATABASE_URL")
	if adminURL == "" {
		t.Fatal("storetest: DATABASE_URL is not set (run `make up` and `make test-integration`)")
	}

	upFiles, err := upMigrations()
	if err != nil {
		t.Fatalf("storetest: read migrations: %v", err)
	}
	template := "radar_tmpl_" + schemaHash(upFiles)
	if err := ensureTemplate(ctx, adminURL, template, upFiles); err != nil {
		t.Fatalf("storetest: build template: %v", err)
	}

	name := "radar_test_" + randomSuffix()
	if err := adminExec(ctx, adminURL, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+
		" TEMPLATE "+pgx.Identifier{template}.Sanitize()); err != nil {
		t.Fatalf("storetest: create test database: %v", err)
	}
	t.Cleanup(func() {
		// t.Context() is already cancelled when cleanups run, so drop its
		// cancellation but keep its values.
		drop := "DROP DATABASE IF EXISTS " + pgx.Identifier{name}.Sanitize() + " WITH (FORCE)"
		if err := adminExec(context.WithoutCancel(ctx), adminURL, drop); err != nil {
			t.Errorf("storetest: drop test database: %v", err)
		}
	})

	testURL, err := withDatabase(adminURL, name)
	if err != nil {
		t.Fatalf("storetest: %v", err)
	}
	pool, err := store.Open(ctx, testURL, "storetest")
	if err != nil {
		t.Fatalf("storetest: %v", err)
	}
	t.Cleanup(pool.Close) // runs before the DROP above (cleanups are LIFO)
	return pool
}

type migrationFile struct {
	name string
	sql  string
}

func upMigrations() ([]migrationFile, error) {
	names, err := fs.Glob(migrations.FS, "*.up.sql")
	if err != nil {
		return nil, err
	}
	slices.Sort(names) // golang-migrate order: zero-padded version prefix
	files := make([]migrationFile, 0, len(names))
	for _, n := range names {
		b, err := fs.ReadFile(migrations.FS, n)
		if err != nil {
			return nil, err
		}
		files = append(files, migrationFile{name: n, sql: string(b)})
	}
	if len(files) == 0 {
		return nil, errors.New("no *.up.sql files embedded")
	}
	return files, nil
}

func schemaHash(files []migrationFile) string {
	h := sha256.New()
	for _, f := range files {
		h.Write([]byte(f.name))
		h.Write([]byte{0})
		h.Write([]byte(f.sql))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// ensureTemplate creates the template database once. It builds into a
// temporary name and renames at the end, so a failed migration never leaves a
// half-built template that later runs would trust.
func ensureTemplate(ctx context.Context, adminURL, template string, files []migrationFile) (err error) {
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return err
	}
	// Cleanup must run even if ctx was cancelled.
	cleanupCtx := context.WithoutCancel(ctx)
	defer conn.Close(cleanupCtx)

	// Session-level lock: held across the CREATE DATABASE statements below,
	// which can't run inside a transaction.
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		return err
	}
	defer func() {
		_, unlockErr := conn.Exec(cleanupCtx, "SELECT pg_advisory_unlock($1)", templateLockKey)
		err = errors.Join(err, unlockErr)
	}()

	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", template).
		Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}

	building := template + "_building"
	quotedBuilding := pgx.Identifier{building}.Sanitize()
	if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+quotedBuilding+" WITH (FORCE)"); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+quotedBuilding); err != nil {
		return err
	}
	if err := migrate(ctx, adminURL, building, files); err != nil {
		_, dropErr := conn.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedBuilding+" WITH (FORCE)")
		return errors.Join(err, dropErr)
	}
	_, err = conn.Exec(ctx, "ALTER DATABASE "+quotedBuilding+" RENAME TO "+pgx.Identifier{template}.Sanitize())
	return err
}

func migrate(ctx context.Context, adminURL, database string, files []migrationFile) error {
	dbURL, err := withDatabase(adminURL, database)
	if err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))

	for _, f := range files {
		// Exec without arguments uses the simple protocol, which allows
		// several statements in one call.
		if _, err := conn.Exec(ctx, f.sql); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return nil
}

func adminExec(ctx context.Context, adminURL, sql string) error {
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	_, err = conn.Exec(ctx, sql)
	return err
}

func withDatabase(rawURL, database string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return "", fmt.Errorf("DATABASE_URL must be a postgres:// URL, got scheme %q", u.Scheme)
	}
	u.Path = "/" + database
	return u.String(), nil
}

func randomSuffix() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b) // crypto/rand.Read never returns an error since Go 1.24
	return strings.ToLower(hex.EncodeToString(b))
}
