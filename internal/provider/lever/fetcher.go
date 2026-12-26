package lever

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kasyap1234/job-radar/internal/httpx"
	"github.com/kasyap1234/job-radar/internal/posting"
	"github.com/kasyap1234/job-radar/internal/source"
)

const (
	ProviderKey     = "lever"
	defaultUSHost   = "api.lever.co"
	defaultEUHost   = "api.eu.lever.co"
	defaultPageSize = 100
	defaultMaxPages = 50
)

// HTTPDoer is the minimal HTTP client interface needed by the fetcher.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type locator struct {
	Token  string `json:"token"`
	Region string `json:"region,omitempty"`
}

// Fetcher collects job postings from a public Lever board with offset pagination
// and US/EU host support.
type Fetcher struct {
	client    HTTPDoer
	usBaseURL string
	euBaseURL string
	pageSize  int
	maxPages  int
	now       func() time.Time
}

// NewFetcher constructs a Lever Fetcher using the standard US and EU hosts.
func NewFetcher(client HTTPDoer) *Fetcher {
	return &Fetcher{
		client:    client,
		usBaseURL: (&url.URL{Scheme: "https", Host: defaultUSHost}).String(),
		euBaseURL: (&url.URL{Scheme: "https", Host: defaultEUHost}).String(),
		pageSize:  defaultPageSize,
		maxPages:  defaultMaxPages,
		now:       time.Now,
	}
}

// New returns the complete Lever source.Provider definition for registration.
func New(client HTTPDoer) source.Provider {
	return source.Provider{
		Key:  ProviderKey,
		Kind: source.KindATSBoard,
		Mode: source.ModeSnapshot,
		Policy: source.AccessPolicy{
			Access: source.AccessPublic,
			Hosts:  []string{defaultUSHost, defaultEUHost},
			HostRate: source.Rate{
				Requests: 2,
				Per:      time.Second,
				Burst:    2,
			},
			DefaultInterval: 60 * time.Minute,
			MinInterval:     10 * time.Minute,
			MaxPages:        defaultMaxPages,
			RespectRobots:   false,
			Retention: source.Retention{
				StoreDescription: true,
				RawFor:           30 * 24 * time.Hour,
			},
			Enabled: true,
		},
		Fetcher:          NewFetcher(client),
		NormalizeLocator: NormalizeLocator,
	}
}

// NormalizeLocator validates and canonicalizes a Lever board locator.
// Supported regions are "" / "us" (default) and "eu".
func NormalizeLocator(raw json.RawMessage) (canonical json.RawMessage, key string, err error) {
	if len(raw) == 0 {
		return nil, "", errors.New("lever: locator is required")
	}

	var loc locator
	if err := json.Unmarshal(raw, &loc); err != nil {
		return nil, "", fmt.Errorf("lever: invalid locator: %w", err)
	}

	token := strings.ToLower(strings.TrimSpace(loc.Token))
	if token == "" {
		return nil, "", errors.New("lever: locator token is required")
	}
	if strings.ContainsAny(token, "/?&# \t\n\r") {
		return nil, "", fmt.Errorf("lever: invalid locator token %q", loc.Token)
	}

	region := strings.ToLower(strings.TrimSpace(loc.Region))
	switch region {
	case "", "us":
		region = ""
		key = token
	case "eu":
		key = "eu:" + token
	default:
		return nil, "", fmt.Errorf("lever: unsupported region %q (want us or eu)", loc.Region)
	}

	out, err := json.Marshal(locator{Token: token, Region: region})
	if err != nil {
		return nil, "", fmt.Errorf("lever: encode locator: %w", err)
	}
	return out, key, nil
}

// Fetch retrieves all open postings from a Lever board across offset pages.
func (f *Fetcher) Fetch(
	ctx context.Context,
	src source.Source,
	emit func(context.Context, source.Page) error,
) (source.Result, error) {
	canonical, _, err := NormalizeLocator(src.Locator)
	if err != nil {
		return source.Result{}, err
	}

	var loc locator
	if err := json.Unmarshal(canonical, &loc); err != nil {
		return source.Result{}, fmt.Errorf("lever: decode canonical locator: %w", err)
	}

	baseURL := f.usBaseURL
	if loc.Region == "eu" {
		baseURL = f.euBaseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")

	pageSize := f.pageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	maxPages := f.maxPages
	if maxPages <= 0 {
		maxPages = defaultMaxPages
	}

	var res source.Result
	for page := 0; page < maxPages; page++ {
		skip := page * pageSize
		endpoint := fmt.Sprintf(
			"%s/v0/postings/%s?mode=json&skip=%d&limit=%d",
			baseURL,
			url.PathEscape(loc.Token),
			skip,
			pageSize,
		)

		batch, err := f.fetchPage(ctx, endpoint)
		res.Requests++
		if err != nil {
			return res, err
		}

		if len(batch) > 0 {
			postings := make([]posting.Posting, 0, len(batch))
			for _, job := range batch {
				p, err := normalize(job, src.CompanyName)
				if err != nil {
					return res, &source.ParseError{Err: err}
				}
				postings = append(postings, p)
			}
			if err := emit(ctx, source.Page{Postings: postings}); err != nil {
				return res, err
			}
		}

		if len(batch) < pageSize {
			res.Complete = true
			return res, nil
		}
	}

	// Hit maxPages safety cap without reaching a short page: not a complete snapshot.
	return res, nil
}

func (f *Fetcher) fetchPage(ctx context.Context, endpoint string) ([]leverJob, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("lever: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lever: request failed: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		// decode below
	case http.StatusNotFound:
		return nil, source.ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, source.ErrBlocked
	case http.StatusTooManyRequests:
		nowFn := f.now
		if nowFn == nil {
			nowFn = time.Now
		}
		delay, _ := httpx.ParseRetryAfter(resp.Header.Get("Retry-After"), nowFn())
		return nil, &source.RateLimitedError{RetryAfter: delay}
	default:
		return nil, fmt.Errorf("lever: unexpected status %d", resp.StatusCode)
	}

	var jobs []leverJob
	if err := json.NewDecoder(resp.Body).Decode(&jobs); err != nil {
		if errors.Is(err, httpx.ErrBodyTooLarge) {
			return nil, err
		}
		return nil, &source.ParseError{Err: err}
	}
	return jobs, nil
}
