package ashby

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
	ProviderKey = "ashby"
	defaultHost = "api.ashbyhq.com"
)

// HTTPDoer is the minimal HTTP client interface needed by the fetcher.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type locator struct {
	Token string `json:"token"`
}

// Fetcher collects job postings from a public Ashby job board.
type Fetcher struct {
	client  HTTPDoer
	baseURL string
	now     func() time.Time
}

// NewFetcher constructs an Ashby Fetcher using the default Ashby API host.
func NewFetcher(client HTTPDoer) *Fetcher {
	return &Fetcher{
		client:  client,
		baseURL: (&url.URL{Scheme: "https", Host: defaultHost}).String(),
		now:     time.Now,
	}
}

// New returns the complete Ashby source.Provider definition for registration.
func New(client HTTPDoer) source.Provider {
	return source.Provider{
		Key:  ProviderKey,
		Kind: source.KindATSBoard,
		Mode: source.ModeSnapshot,
		Policy: source.AccessPolicy{
			Access: source.AccessPublic,
			Hosts:  []string{defaultHost},
			HostRate: source.Rate{
				Requests: 2,
				Per:      time.Second,
				Burst:    2,
			},
			DefaultInterval: 60 * time.Minute,
			MinInterval:     10 * time.Minute,
			MaxPages:        1,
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

// NormalizeLocator validates and canonicalizes an Ashby board locator.
func NormalizeLocator(raw json.RawMessage) (canonical json.RawMessage, key string, err error) {
	if len(raw) == 0 {
		return nil, "", errors.New("ashby: locator is required")
	}

	var loc locator
	if err := json.Unmarshal(raw, &loc); err != nil {
		return nil, "", fmt.Errorf("ashby: invalid locator: %w", err)
	}

	token := strings.ToLower(strings.TrimSpace(loc.Token))
	if token == "" {
		return nil, "", errors.New("ashby: locator token is required")
	}
	if strings.ContainsAny(token, "/?&# \t\n\r") {
		return nil, "", fmt.Errorf("ashby: invalid locator token %q", loc.Token)
	}

	out, err := json.Marshal(locator{Token: token})
	if err != nil {
		return nil, "", fmt.Errorf("ashby: encode locator: %w", err)
	}
	return out, token, nil
}

// Fetch retrieves all listed postings from an Ashby job board and emits them as one page.
func (f *Fetcher) Fetch(
	ctx context.Context,
	src source.Source,
	emit func(context.Context, source.Page) error,
) (source.Result, error) {
	_, token, err := NormalizeLocator(src.Locator)
	if err != nil {
		return source.Result{}, err
	}

	endpoint := fmt.Sprintf(
		"%s/posting-api/job-board/%s?includeCompensation=true",
		strings.TrimRight(f.baseURL, "/"),
		url.PathEscape(token),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return source.Result{}, fmt.Errorf("ashby: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	httpx.ApplyValidators(req, httpx.Validators{
		ETag:         src.ETag,
		LastModified: src.LastModified,
	})

	resp, err := f.client.Do(req)
	if err != nil {
		return source.Result{}, fmt.Errorf("ashby: request failed: %w", err)
	}
	defer resp.Body.Close()

	res := source.Result{Requests: 1}

	switch resp.StatusCode {
	case http.StatusOK:
		// decode below
	case http.StatusNotModified:
		v := httpx.ExtractValidators(resp)
		if v.ETag == "" {
			v.ETag = src.ETag
		}
		if v.LastModified == "" {
			v.LastModified = src.LastModified
		}
		res.Complete = true
		res.NotModified = true
		res.ETag = v.ETag
		res.LastModified = v.LastModified
		return res, nil
	case http.StatusNotFound:
		return res, source.ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return res, source.ErrBlocked
	case http.StatusTooManyRequests:
		nowFn := f.now
		if nowFn == nil {
			nowFn = time.Now
		}
		delay, _ := httpx.ParseRetryAfter(resp.Header.Get("Retry-After"), nowFn())
		return res, &source.RateLimitedError{RetryAfter: delay}
	default:
		return res, fmt.Errorf("ashby: unexpected status %d", resp.StatusCode)
	}

	var payload ashbyResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		if errors.Is(err, httpx.ErrBodyTooLarge) {
			return res, err
		}
		return res, &source.ParseError{Err: err}
	}

	postings := make([]posting.Posting, 0, len(payload.Jobs))
	for _, job := range payload.Jobs {
		if job.IsListed != nil && !*job.IsListed {
			continue
		}
		p, err := normalize(job, src.CompanyName)
		if err != nil {
			return res, &source.ParseError{Err: err}
		}
		postings = append(postings, p)
	}

	if len(postings) > 0 {
		if err := emit(ctx, source.Page{Postings: postings}); err != nil {
			return res, err
		}
	}

	v := httpx.ExtractValidators(resp)
	res.Complete = true
	res.ETag = v.ETag
	res.LastModified = v.LastModified
	return res, nil
}
