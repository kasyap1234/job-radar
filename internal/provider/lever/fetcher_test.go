package lever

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
	canonical, key, err := NormalizeLocator(json.RawMessage(`{"token":" Palantir ","region":"US"}`))
	if err != nil {
		t.Fatalf("NormalizeLocator US error: %v", err)
	}
	if key != "palantir" || string(canonical) != `{"token":"palantir"}` {
		t.Errorf("US got (%s, %q), want ({\x22token\x22:\x22palantir\x22}, palantir)", canonical, key)
	}

	canonicalEU, keyEU, err := NormalizeLocator(json.RawMessage(`{"token":"Spotify","region":"EU"}`))
	if err != nil {
		t.Fatalf("NormalizeLocator EU error: %v", err)
	}
	if keyEU != "eu:spotify" || string(canonicalEU) != `{"token":"spotify","region":"eu"}` {
		t.Errorf("EU got (%s, %q)", canonicalEU, keyEU)
	}

	for _, bad := range []string{``, `{}`, `{"token":"x","region":"ap"}`, `{"token":"a/b"}`} {
		if _, _, err := NormalizeLocator(json.RawMessage(bad)); err == nil {
			t.Errorf("NormalizeLocator(%q) succeeded, want error", bad)
		}
	}
}

func TestFetcher_Pagination(t *testing.T) {
	page1 := readFixture(t, "page1.json")
	page2 := readFixture(t, "page2.json")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		switch r.URL.Query().Get("skip") {
		case "0":
			_, _ = w.Write(page1)
		case "2":
			_, _ = w.Write(page2)
		default:
			t.Errorf("unexpected skip=%q", r.URL.Query().Get("skip"))
		}
	}))
	defer srv.Close()

	f := NewFetcher(srv.Client())
	f.usBaseURL = srv.URL
	f.pageSize = 2

	var pages int
	var got []posting.Posting
	res, err := f.Fetch(context.Background(), source.Source{
		Provider:    ProviderKey,
		CompanyName: "Palantir",
		Locator:     json.RawMessage(`{"token":"palantir"}`),
	}, func(_ context.Context, page source.Page) error {
		pages++
		got = append(got, page.Postings...)
		return nil
	})
	if err != nil {
		t.Fatalf("Fetch returned unexpected error: %v", err)
	}
	if !res.Complete || res.Requests != 2 || pages != 2 || len(got) != 3 {
		t.Fatalf("unexpected pagination result: res=%+v pages=%d len=%d", res, pages, len(got))
	}
	if got[0].WorkplaceType != posting.WorkplaceHybrid || got[0].EmploymentType != "full_time" {
		t.Errorf("unexpected first posting: %+v", got[0])
	}
	if got[1].DescriptionFormat != "text" || got[2].EmploymentType != "intern" {
		t.Errorf("unexpected postings 1/2: %+v %+v", got[1], got[2])
	}
}

func TestFetcher_EUHost(t *testing.T) {
	page2 := readFixture(t, "page2.json")

	usCalled := false
	usSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		usCalled = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer usSrv.Close()

	euCalled := false
	euSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		euCalled = true
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(page2)
	}))
	defer euSrv.Close()

	f := NewFetcher(euSrv.Client())
	f.usBaseURL = usSrv.URL
	f.euBaseURL = euSrv.URL

	res, err := f.Fetch(context.Background(), source.Source{
		CompanyName: "Spotify",
		Locator:     json.RawMessage(`{"token":"spotify","region":"eu"}`),
	}, func(_ context.Context, _ source.Page) error {
		return nil
	})
	if err != nil {
		t.Fatalf("Fetch EU error: %v", err)
	}
	if usCalled || !euCalled || !res.Complete {
		t.Errorf("expected EU host only, got usCalled=%v euCalled=%v res=%+v", usCalled, euCalled, res)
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
		f.usBaseURL = srv.URL

		emitCalled := false
		res, err := f.Fetch(context.Background(), source.Source{
			Locator: json.RawMessage(`{"token":"empty"}`),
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
			header: "30",
			check: func(t *testing.T, err error) {
				var rle *source.RateLimitedError
				if !errors.As(err, &rle) || rle.RetryAfter != 30*time.Second {
					t.Fatalf("got %v, want RateLimitedError(30s)", err)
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
			f.usBaseURL = srv.URL

			_, err := f.Fetch(context.Background(), source.Source{
				Locator: json.RawMessage(`{"token":"palantir"}`),
			}, func(_ context.Context, _ source.Page) error { return nil })
			if err == nil {
				t.Fatal("expected error")
			}
			tc.check(t, err)
		})
	}
}
