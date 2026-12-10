//go:build integration

package seed

import (
	"testing"

	"github.com/kasyap1234/job-radar/internal/ats"
	"github.com/kasyap1234/job-radar/internal/store/storetest"
)

func TestImportIsIdempotent(t *testing.T) {
	pool := storetest.New(t)
	ctx := t.Context()

	entries := []Entry{
		{Name: "Stripe", Provider: ats.Greenhouse, Token: "stripe"},
		{Name: "Acme", Provider: ats.Greenhouse, Token: "acme"},
		{Name: "acme", Provider: ats.Lever, Token: "acme"}, // same company, other provider
	}

	first, err := Import(ctx, pool, entries)
	if err != nil {
		t.Fatalf("first import: %v", err)
	}
	if want := (Result{CompaniesCreated: 2, SourcesCreated: 3}); first != want {
		t.Errorf("first import = %+v, want %+v", first, want)
	}

	second, err := Import(ctx, pool, entries)
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	if want := (Result{SourcesExisting: 3}); second != want {
		t.Errorf("second import = %+v, want %+v", second, want)
	}

	var companies, sources int
	if err := pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM companies), (SELECT count(*) FROM sources)").
		Scan(&companies, &sources); err != nil {
		t.Fatal(err)
	}
	if companies != 2 || sources != 3 {
		t.Errorf("rows: companies=%d sources=%d, want 2 and 3", companies, sources)
	}
}

func TestImportSetsSourceDefaults(t *testing.T) {
	pool := storetest.New(t)
	ctx := t.Context()

	if _, err := Import(ctx, pool, []Entry{{Name: "Linear", Provider: ats.Ashby, Token: "linear"}}); err != nil {
		t.Fatal(err)
	}

	var kind, mode, origin, status, locator string
	var intervalMinutes float64
	var due bool
	err := pool.QueryRow(ctx, `
		SELECT kind, mode, origin, status, locator::text,
		       extract(epoch FROM fetch_interval) / 60, next_fetch_at <= now()
		FROM sources WHERE provider = 'ashby' AND locator_key = 'linear'`).
		Scan(&kind, &mode, &origin, &status, &locator, &intervalMinutes, &due)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "ats_board" || mode != "snapshot" || origin != "import" || status != "active" {
		t.Errorf("kind/mode/origin/status = %s/%s/%s/%s", kind, mode, origin, status)
	}
	if locator != `{"token": "linear"}` {
		t.Errorf("locator = %s", locator)
	}
	if intervalMinutes != 60 {
		t.Errorf("fetch_interval = %v min, want 60", intervalMinutes)
	}
	if !due {
		t.Error("a newly imported source should be due immediately")
	}
}
