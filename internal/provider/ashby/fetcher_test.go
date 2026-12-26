package ashby

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kasyap1234/job-radar/internal/posting"
	"github.com/kasyap1234/job-radar/internal/source"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

func TestNormalizeLocator(t *testing.T) {
	canonical, key, err := NormalizeLocator(json.RawMessage(`{"token":" Linear "}`))
	if err != nil {
		t.Fatalf("NormalizeLocator error: %v", err)
	}
	if key != "linear" || string(canonical) != `{"token":"linear"}` {
		t.Errorf("got (%s, %q), want linear", canonical, key)
	}

	for _, bad := range []string{``, `{}`, `{"token":" "}`, `{"token":"a/b"}`} {
		if _, _, err := NormalizeLocator(json.RawMessage(bad)); err == nil {
			t.Errorf("NormalizeLocator(%q) succeeded, want error", bad)
		}
	}
}

func TestFetcher_NormalBoardSkipsUnlisted(t *testing.T) {
	body := readFixture(t, "normal.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/posting-api/job-board/linear" || r.URL.RawQuery != "includeCompensation=true" {
			t.Errorf("unexpected request %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	f := NewFetcher(srv.Client())
	f.baseURL = srv.URL

	var got []posting.Posting
	res, err := f.Fetch(context.Background(), source.Source{
		Provider:    ProviderKey,
		CompanyName: "Linear",
		Locator:     json.RawMessage(`{"token":"linear"}`),
	}, func(_ context.Context, page source.Page) error {
		got = append(got, page.Postings...)
		return nil
	})
	if err != nil {
		t.Fatalf("Fetch returned unexpected error: %v", err)
	}
	if !res.Complete || res.Requests != 1 || len(got) != 1 {
		t.Fatalf("unexpected result: res=%+v len=%d", res, len(got))
	}
	p := got[0]
	if p.ExternalID != "ash-1" || p.WorkplaceType != posting.WorkplaceHybrid || p.EmploymentType != "full_time" {
		t.Errorf("unexpected posting: %+v", p)
	}
	if len(p.Locations) != 2 {
		t.Errorf("expected 2 locations, got %+v", p.Locations)
	}
	if p.Compensation == nil || p.Compensation.Currency != "USD" || p.Compensation.Min != 180000 || p.Compensation.Period != "year" {
		t.Errorf("unexpected compensation: %+v", p.Compensation)
	}
}

func TestFetcher_EmptyAndErrors(t *testing.T) {
	t.Run("empty board", func(t *testing.T) {
		body := readFixture(t, "empty.json")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
		}))
		defer srv.Close()

		f := NewFetcher(srv.Client())
		f.baseURL = srv.URL

		emitCalled := false
		res, err := f.Fetch(context.Background(), source.Source{
			Locator: json.RawMessage(`{"token":"linear"}`),
		}, func(_ context.Context, _ source.Page) error {
			emitCalled = true
			return nil
		})
		if err != nil || emitCalled || !res.Complete {
			t.Fatalf("unexpected empty board result: err=%v emit=%v res=%+v", err, emitCalled, res)
		}
	})

	tests := []struct {
		name   string
		status int
		header string
		file   string
		check  func(*testing.T, error)
	}{
		{
			name:   "404",
			status: http.StatusNotFound,
			check: func(t *testing.T, err error) {
				if !errors.Is(err, source.ErrNotFound) {
					t.Fatalf("got %v, want ErrNotFound", err)
				}
			},
		},
		{
			name:   "403 html",
			status: http.StatusForbidden,
			file:   "blocked.html",
			check: func(t *testing.T, err error) {
				if !errors.Is(err, source.ErrBlocked) {
					t.Fatalf("got %v, want ErrBlocked", err)
				}
			},
		},
		{
			name:   "429 retry-after",
			status: http.StatusTooManyRequests,
			header: "60",
			check: func(t *testing.T, err error) {
				var rle *source.RateLimitedError
				if !errors.As(err, &rle) || rle.RetryAfter != 60*time.Second {
					t.Fatalf("got %v, want RateLimitedError(60s)", err)
				}
			},
		},
		{
			name:   "malformed json",
			status: http.StatusOK,
			file:   "malformed.json",
			check: func(t *testing.T, err error) {
				var pe *source.ParseError
				if !errors.As(err, &pe) {
					t.Fatalf("got %v, want ParseError", err)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var body []byte
			if tc.file != "" {
				body = readFixture(t, tc.file)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.header != "" {
					w.Header().Set("Retry-After", tc.header)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write(body)
			}))
			defer srv.Close()

			f := NewFetcher(srv.Client())
			f.baseURL = srv.URL

			_, err := f.Fetch(context.Background(), source.Source{
				Locator: json.RawMessage(`{"token":"linear"}`),
			}, func(_ context.Context, _ source.Page) error { return nil })
			if err == nil {
				t.Fatal("expected error")
			}
			tc.check(t, err)
		})
	}
}
