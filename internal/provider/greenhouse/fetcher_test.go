package greenhouse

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
	canonical, key, err := NormalizeLocator(json.RawMessage(`{"token":"  Stripe  "}`))
	if err != nil {
		t.Fatalf("NormalizeLocator returned unexpected error: %v", err)
	}
	if key != "stripe" {
		t.Errorf("key = %q, want %q", key, "stripe")
	}
	if string(canonical) != `{"token":"stripe"}` {
		t.Errorf("canonical = %s, want %s", canonical, `{"token":"stripe"}`)
	}

	badInputs := []string{
		``,
		`{}`,
		`{"token":"   "}`,
		`{"token":"bad/token"}`,
		`not-json`,
	}
	for _, raw := range badInputs {
		if _, _, err := NormalizeLocator(json.RawMessage(raw)); err == nil {
			t.Errorf("NormalizeLocator(%q) succeeded, want error", raw)
		}
	}
}

func TestFetcher_NormalBoard(t *testing.T) {
	body := readFixture(t, "normal.json")

	var gotPath, gotQuery, gotIfNoneMatch string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotIfNoneMatch = r.Header.Get("If-None-Match")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", `W/"gh-etag-1"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	f := NewFetcher(srv.Client())
	f.baseURL = srv.URL

	var emitted []posting.Posting
	res, err := f.Fetch(context.Background(), source.Source{
		Provider:    ProviderKey,
		CompanyName: "Stripe",
		Locator:     json.RawMessage(`{"token":"stripe"}`),
		ETag:        `W/"old-etag"`,
	}, func(_ context.Context, page source.Page) error {
		emitted = append(emitted, page.Postings...)
		return nil
	})
	if err != nil {
		t.Fatalf("Fetch returned unexpected error: %v", err)
	}

	if gotPath != "/v1/boards/stripe/jobs" || gotQuery != "content=true" {
		t.Errorf("request = %s?%s, want /v1/boards/stripe/jobs?content=true", gotPath, gotQuery)
	}
	if gotIfNoneMatch != `W/"old-etag"` {
		t.Errorf("If-None-Match = %q, want %q", gotIfNoneMatch, `W/"old-etag"`)
	}
	if !res.Complete || res.NotModified || res.Requests != 1 || res.ETag != `W/"gh-etag-1"` {
		t.Errorf("unexpected result: %+v", res)
	}
	if len(emitted) != 2 {
		t.Fatalf("len(emitted) = %d, want 2", len(emitted))
	}
	if emitted[0].ExternalID != "4012345" || emitted[0].CompanyName != "Stripe" || emitted[0].Department != "Engineering, Infrastructure" {
		t.Errorf("unexpected first posting: %+v", emitted[0])
	}
	if len(emitted[1].Locations) != 2 || emitted[1].Locations[0].Raw != "Dublin" {
		t.Errorf("expected office fallback locations, got: %+v", emitted[1].Locations)
	}
}

func TestFetcher_EmptyBoardAndExtraFields(t *testing.T) {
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
			CompanyName: "Stripe",
			Locator:     json.RawMessage(`{"token":"stripe"}`),
		}, func(_ context.Context, _ source.Page) error {
			emitCalled = true
			return nil
		})
		if err != nil {
			t.Fatalf("Fetch returned unexpected error: %v", err)
		}
		if emitCalled {
			t.Error("emit should not be called for an empty board")
		}
		if !res.Complete || res.Requests != 1 {
			t.Errorf("unexpected result: %+v", res)
		}
	})

	t.Run("unknown extra fields", func(t *testing.T) {
		body := readFixture(t, "extra_fields.json")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
		}))
		defer srv.Close()

		f := NewFetcher(srv.Client())
		f.baseURL = srv.URL

		var got []posting.Posting
		res, err := f.Fetch(context.Background(), source.Source{
			CompanyName: "Acme",
			Locator:     json.RawMessage(`{"token":"acme"}`),
		}, func(_ context.Context, page source.Page) error {
			got = append(got, page.Postings...)
			return nil
		})
		if err != nil {
			t.Fatalf("Fetch returned unexpected error: %v", err)
		}
		if !res.Complete || len(got) != 1 || got[0].ExternalID != "9001" {
			t.Errorf("unexpected result/postings: res=%+v got=%+v", res, got)
		}
	})
}

func TestFetcher_NotModified(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()

	f := NewFetcher(srv.Client())
	f.baseURL = srv.URL

	res, err := f.Fetch(context.Background(), source.Source{
		Locator:      json.RawMessage(`{"token":"stripe"}`),
		ETag:         `W/"keep-me"`,
		LastModified: "Wed, 21 Oct 2026 07:28:00 GMT",
	}, func(_ context.Context, _ source.Page) error {
		t.Fatal("emit must not be called on 304")
		return nil
	})
	if err != nil {
		t.Fatalf("Fetch returned unexpected error: %v", err)
	}
	if !res.Complete || !res.NotModified || res.ETag != `W/"keep-me"` || res.LastModified != "Wed, 21 Oct 2026 07:28:00 GMT" {
		t.Errorf("unexpected 304 result: %+v", res)
	}
}

func TestFetcher_ErrorClassification(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		headers    map[string]string
		fixture    string
		checkError func(t *testing.T, err error)
	}{
		{
			name:   "404 not found",
			status: http.StatusNotFound,
			checkError: func(t *testing.T, err error) {
				if !errors.Is(err, source.ErrNotFound) {
					t.Fatalf("err = %v, want source.ErrNotFound", err)
				}
			},
		},
		{
			name:    "403 html blocked",
			status:  http.StatusForbidden,
			fixture: "blocked.html",
			checkError: func(t *testing.T, err error) {
				if !errors.Is(err, source.ErrBlocked) {
					t.Fatalf("err = %v, want source.ErrBlocked", err)
				}
			},
		},
		{
			name:    "429 with Retry-After",
			status:  http.StatusTooManyRequests,
			headers: map[string]string{"Retry-After": "45"},
			checkError: func(t *testing.T, err error) {
				var rle *source.RateLimitedError
				if !errors.As(err, &rle) {
					t.Fatalf("err = %v, want *source.RateLimitedError", err)
				}
				if rle.RetryAfter != 45*time.Second {
					t.Errorf("RetryAfter = %v, want 45s", rle.RetryAfter)
				}
			},
		},
		{
			name:    "malformed json",
			status:  http.StatusOK,
			fixture: "malformed.json",
			checkError: func(t *testing.T, err error) {
				var pe *source.ParseError
				if !errors.As(err, &pe) {
					t.Fatalf("err = %v, want *source.ParseError", err)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var body []byte
			if tc.fixture != "" {
				body = readFixture(t, tc.fixture)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range tc.headers {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write(body)
			}))
			defer srv.Close()

			f := NewFetcher(srv.Client())
			f.baseURL = srv.URL

			res, err := f.Fetch(context.Background(), source.Source{
				CompanyName: "Stripe",
				Locator:     json.RawMessage(`{"token":"stripe"}`),
			}, func(_ context.Context, _ source.Page) error {
				return nil
			})
			if err == nil {
				t.Fatal("Fetch succeeded, want error")
			}
			if res.Requests != 1 {
				t.Errorf("Requests = %d, want 1", res.Requests)
			}
			tc.checkError(t, err)
		})
	}
}
