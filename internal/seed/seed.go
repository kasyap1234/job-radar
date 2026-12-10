// Package seed loads hand-curated company lists (configs/companies.yaml) and
// imports them as companies and sources. Importing is idempotent: running it
// again creates nothing new.
package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.yaml.in/yaml/v3"

	"github.com/kasyap1234/job-radar/internal/ats"
	"github.com/kasyap1234/job-radar/internal/store/db"
)

// defaultATSInterval is the fetch interval for imported ATS boards
// (06-provider-matrix.md). It moves into each provider's AccessPolicy in M2.
const defaultATSInterval = 60 * time.Minute

// Entry is one company/board line from the seed file.
type Entry struct {
	Name     string
	Provider ats.Provider
	Token    string
}

type rawEntry struct {
	Name  string `yaml:"name"`
	ATS   string `yaml:"ats"`
	Token string `yaml:"token"`
}

type rawFile struct {
	Companies []rawEntry `yaml:"companies"`
}

// Parse reads a seed document and validates every entry. It reports all
// problems at once, so a 500-line file doesn't need 500 edit-and-retry rounds.
func Parse(r io.Reader) ([]Entry, error) {
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true) // a typo like "tokne:" is an error, not a silently empty field

	var f rawFile
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("seed: file is empty")
		}
		return nil, fmt.Errorf("seed: decode: %w", err)
	}

	var (
		entries = make([]Entry, 0, len(f.Companies))
		errs    []error
		seen    = make(map[string]int) // provider/token → first entry number
	)
	for i, raw := range f.Companies {
		n := i + 1 // humans count from 1
		name := strings.TrimSpace(raw.Name)
		token := strings.TrimSpace(raw.Token)

		provider, err := ats.ParseProvider(raw.ATS)
		if err != nil {
			errs = append(errs, fmt.Errorf("entry %d (%q): %w", n, name, err))
		}
		if name == "" {
			errs = append(errs, fmt.Errorf("entry %d: name is required", n))
		}
		if token == "" {
			errs = append(errs, fmt.Errorf("entry %d (%q): token is required", n, name))
		}
		if err != nil || name == "" || token == "" {
			continue
		}

		key := string(provider) + "/" + token
		if first, dup := seen[key]; dup {
			errs = append(errs, fmt.Errorf("entry %d (%q): duplicate of entry %d (%s)", n, name, first, key))
			continue
		}
		seen[key] = n
		entries = append(entries, Entry{Name: name, Provider: provider, Token: token})
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("seed: invalid file:\n%w", errors.Join(errs...))
	}
	return entries, nil
}

// Result counts what an import did.
type Result struct {
	CompaniesCreated int
	SourcesCreated   int
	SourcesExisting  int
}

// Import writes entries in a single transaction: either the whole file is
// imported or nothing is. Companies are matched by normalized name through
// company_aliases, sources by (provider, locator_key).
func Import(ctx context.Context, pool *pgxpool.Pool, entries []Entry) (Result, error) {
	var res Result
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		res = Result{} // reset in case BeginFunc is ever retried by a caller
		q := db.New(tx)

		if err := q.LockSeedImport(ctx); err != nil {
			return fmt.Errorf("lock: %w", err)
		}

		for _, e := range entries {
			companyID, created, err := companyFor(ctx, q, e.Name)
			if err != nil {
				return fmt.Errorf("company %q: %w", e.Name, err)
			}
			if created {
				res.CompaniesCreated++
			}

			locator, err := json.Marshal(struct {
				Token string `json:"token"`
			}{e.Token})
			if err != nil {
				return fmt.Errorf("source %s/%s: encode locator: %w", e.Provider, e.Token, err)
			}

			_, err = q.CreateImportedSource(ctx, db.CreateImportedSourceParams{
				CompanyID:            &companyID,
				Provider:             string(e.Provider),
				Kind:                 "ats_board",
				Mode:                 "snapshot",
				Locator:              locator,
				LocatorKey:           e.Token,
				FetchIntervalSeconds: int64(defaultATSInterval / time.Second),
			})
			switch {
			case err == nil:
				res.SourcesCreated++
			case errors.Is(err, pgx.ErrNoRows): // ON CONFLICT DO NOTHING: already there
				res.SourcesExisting++
			default:
				return fmt.Errorf("source %s/%s: %w", e.Provider, e.Token, err)
			}
		}
		return nil
	})
	if err != nil {
		return Result{}, fmt.Errorf("seed: import: %w", err)
	}
	return res, nil
}

// companyFor returns the company with this (normalized) name, creating it if
// needed. Safe without ON CONFLICT because Import holds the seed-import lock.
func companyFor(ctx context.Context, q *db.Queries, name string) (id int64, created bool, err error) {
	alias := normalizeName(name)
	id, err = q.CompanyIDByAlias(ctx, db.CompanyIDByAliasParams{Kind: "name", Value: alias})
	if err == nil {
		return id, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, err
	}

	id, err = q.CreateCompany(ctx, name)
	if err != nil {
		return 0, false, err
	}
	if err := q.CreateCompanyAlias(ctx, db.CreateCompanyAliasParams{CompanyID: id, Kind: "name", Value: alias}); err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// normalizeName makes "Grafana  Labs" and "grafana labs" the same company.
func normalizeName(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}
