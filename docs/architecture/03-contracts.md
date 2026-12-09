# 03 — Domain model and Go contracts

These are the types and interfaces the services are built around. They're
written as Go so the shapes are exact, but they live here until the milestone
that implements them. Names and packages follow the layout in
[01-overview](01-overview.md#repository-layout-target).

Design rules used throughout:

- **Interfaces only at real seams.** There are three: `Fetcher`, `Detector`,
  `Validator`. Each has many implementations (one per provider/detector), and
  that's the only reason they're interfaces.
- **No repository interfaces over the database.** sqlc already generates a typed
  `Queries` struct. Wrapping it in a hand-written `Store` interface would add a
  layer that only exists for mocks, and mocks of SQL hide the bugs that matter
  (constraint violations, locking, transaction scope). Database code is tested
  against a real Postgres.
- **Pure where possible.** Detectors, normalizers, lifecycle decisions and
  content hashing are plain functions with no I/O. That makes them cheap to
  table-test and impossible to get wrong because of a network flake.
- **Explicit wiring.** Each `main` builds its dependencies and passes them in.
  No `init()` self-registration, no globals.

## Normalized posting (`internal/posting`)

What every provider converts its payload into.

```go
package posting

// WorkplaceType says where the work happens.
type WorkplaceType string

const (
	WorkplaceUnknown WorkplaceType = "unknown"
	WorkplaceOnsite  WorkplaceType = "onsite"
	WorkplaceHybrid  WorkplaceType = "hybrid"
	WorkplaceRemote  WorkplaceType = "remote"
)

type Location struct {
	Raw     string `json:"raw"`               // exactly as the source wrote it
	City    string `json:"city,omitempty"`
	Region  string `json:"region,omitempty"`
	Country string `json:"country,omitempty"` // ISO 3166-1 alpha-2 when known
	Remote  bool   `json:"remote,omitempty"`  // "Remote - EU" style entries
}

type Compensation struct {
	Currency string  `json:"currency"` // ISO 4217
	Min      float64 `json:"min,omitempty"`
	Max      float64 `json:"max,omitempty"`
	Period   string  `json:"period"`   // "year", "month", "hour"
	Raw      string  `json:"raw,omitempty"`
}

// Posting is one job posting as a single source describes it.
// Zero time values mean "unknown" (stored as NULL).
type Posting struct {
	ExternalID        string // provider's ID; numbers are formatted as strings
	Title             string
	CompanyName       string // as the source names it; may differ from our company
	Locations         []Location
	WorkplaceType     WorkplaceType
	EmploymentType    string // "full_time", "part_time", "contract", "intern", "" if unknown
	Department        string
	URL               string // human-facing posting page
	ApplyURL          string
	Description       string
	DescriptionFormat string // "html" or "text"
	Compensation      *Compensation
	PostedAt          time.Time
	UpdatedAt         time.Time
	ValidThrough      time.Time
	Raw               json.RawMessage // original payload for this posting
}

// Validate reports the first missing required field.
func (p Posting) Validate() error

// ContentHash is a SHA-256 over the normalized, user-visible fields.
// Raw and UpdatedAt are excluded: providers reorder JSON keys and bump
// timestamps without real changes, which would turn every run into "updated".
func (p Posting) ContentHash() [32]byte
```

Decision — `time.Time` with zero value vs `*time.Time`: the existing
`internal/ats.Job` uses pointers. Both work. Zero values remove nil checks from
every caller and `t.IsZero()` reads clearly. The only place that needs to know
about NULL is the store mapping, so the conversion lives there.

## Sources (`internal/source`)

```go
package source

type Kind string

const (
	KindATSBoard      Kind = "ats_board"
	KindCareersSite   Kind = "careers_site"
	KindFeed          Kind = "feed"
	KindAggregatorAPI Kind = "aggregator_api"
)

// Mode says what a fetch result means. See "Collection modes" below.
type Mode string

const (
	ModeSnapshot    Mode = "snapshot"
	ModeIncremental Mode = "incremental"
	ModeSearch      Mode = "search"
)

// Source is the subset of a sources row a Fetcher needs.
type Source struct {
	ID           int64
	Provider     string
	Kind         Kind
	Mode         Mode
	Locator      json.RawMessage // provider-specific, already normalized
	Cursor       json.RawMessage // incremental position from the last committed run
	ETag         string
	LastModified string
}
```

### Fetcher

```go
// Page is one batch of postings. Fetchers emit pages as they go so memory
// stays bounded and progress is persisted incrementally.
type Page struct {
	Postings []posting.Posting
	Removed  []string // external IDs the source explicitly reports as gone (incremental only)
}

type Result struct {
	Complete     bool            // snapshot: every page was fetched; incremental: reached the end of the feed
	NotModified  bool            // conditional request returned 304; no pages emitted
	NextCursor   json.RawMessage // incremental only; committed in the finalize TX
	ETag         string
	LastModified string
	Requests     int             // HTTP requests made, for quota accounting
}

// Fetcher collects one source. It must:
//   - honour ctx cancellation between and during requests,
//   - call emit once per page, in order, and stop if emit returns an error,
//   - never write to the database itself,
//   - return errors classified with the sentinel/typed errors below.
type Fetcher interface {
	Fetch(ctx context.Context, src Source, emit func(context.Context, Page) error) (Result, error)
}
```

Why a callback instead of returning `[]Posting`? The biggest boards have ~10k
postings with full HTML descriptions (tens of MB). A callback lets the fetch
orchestrator persist each page in its own short transaction and extend the
lease between pages. A Go 1.23 iterator (`iter.Seq2[Page, error]`) would work
too, but the result values (cursor, ETag, completeness) arrive only at the end,
which an iterator can't return cleanly.

### Error classification

```go
var (
	ErrNotFound = errors.New("source not found")    // board deleted / 404 on the root resource
	ErrBlocked  = errors.New("access blocked")      // 401, 403, CAPTCHA or bot challenge: never retried automatically
	ErrPolicy   = errors.New("blocked by policy")   // robots.txt disallow, quota exhausted, provider disabled
)

type RateLimitedError struct{ RetryAfter time.Duration } // 429 / 503 with Retry-After
type ParseError struct{ Err error }                       // payload didn't match what we expect
// Anything else is treated as transient.
```

The fetch orchestrator maps these to `fetch_runs.error_class` and to the source
status/backoff (table in [05-reliability](05-reliability.md#retry-and-backoff-policy)).

### Access policy

Policy is data attached to a provider in code, so it's reviewed in PRs and
visible in one place. `sources.settings` may make a policy *stricter* for one
source, never looser.

```go
type Access string

const (
	AccessPublic  Access = "public"   // documented, unauthenticated
	AccessAPIKey  Access = "api_key"  // we hold a key issued to us
	AccessPartner Access = "partner"  // needs a signed agreement; disabled until we have one
)

type Rate struct {
	Requests int
	Per      time.Duration
	Burst    int
}

type Attribution struct {
	Required bool
	Text     string // e.g. "Jobs by Adzuna"
	LinkBack bool   // must link to the posting URL on the source
}

type Retention struct {
	StoreDescription bool          // false → description column stays NULL
	RawFor           time.Duration // how long to keep raw payloads (0 = don't store)
	PostingsFor      time.Duration // hard-delete postings after this (0 = no limit)
}

type AccessPolicy struct {
	Access          Access
	CredentialEnv   string        // env var holding the key, empty for public
	Hosts           []string      // hosts contacted; rate-limit buckets are per host
	HostRate        Rate          // politeness per host
	DailyQuota      int           // per credential; 0 = none
	DefaultInterval time.Duration
	MinInterval     time.Duration // hard floor even if an operator asks for faster
	MaxPages        int           // safety cap per run
	RespectRobots   bool          // true for website crawling
	Attribution     Attribution
	Retention       Retention
	TermsURL        string
	ReviewedOn      string        // YYYY-MM-DD of the last terms review
	Enabled         bool          // false until the terms review says we may use it
}
```

### Provider and registry

```go
// Provider bundles everything the system knows about one provider.
// It's a struct, not an interface: optional capabilities are nil fields
// instead of type assertions, and the registry stays a plain map.
type Provider struct {
	Key       string // "greenhouse", "rss", "adzuna"…
	Kind      Kind
	Mode      Mode
	Policy    AccessPolicy
	Fetcher   Fetcher
	Validator discovery.Validator // nil if candidates can't be validated (e.g. manual-only)

	// NormalizeLocator validates a raw locator and returns its canonical form
	// and unique key, e.g. {"token":" Stripe "} → {"token":"stripe"}, "stripe".
	NormalizeLocator func(raw json.RawMessage) (canonical json.RawMessage, key string, err error)
}

type Registry struct{ byKey map[string]Provider }

// NewRegistry fails on duplicate keys or missing required fields, so a wiring
// mistake fails at startup, not at 3am on the first fetch.
func NewRegistry(providers ...Provider) (*Registry, error)
func (r *Registry) Get(key string) (Provider, bool)
func (r *Registry) All() []Provider // sorted by key
```

Wiring in a `main` (sketch):

```go
reg, err := source.NewRegistry(
	greenhouse.New(httpClient),
	lever.New(httpClient),
	ashby.New(httpClient),
	rss.New(httpClient),
)
```

Each provider package exports `New(doer HTTPDoer) source.Provider`, where
`HTTPDoer` is `interface{ Do(*http.Request) (*http.Response, error) }`. In
production it's the polite client from `internal/httpx` (User-Agent, timeouts,
body-size limit, robots, rate limit, `Retry-After`). In tests it's a plain
`*http.Client` pointed at an `httptest.Server` serving recorded fixtures.

## Discovery (`internal/discovery`)

```go
package discovery

type Target struct {
	ID          int64
	Domain      string // "stripe.com"
	CompanyName string // may be empty
}

// Document is a page the worker already fetched for a target.
type Document struct {
	URL         string // final URL after redirects
	StatusCode  int
	ContentType string
	Body        []byte // capped (e.g. 2 MiB)
}

type Evidence struct {
	URL   string `json:"url"`   // where we saw it
	Rule  string `json:"rule"`  // e.g. "link:boards.greenhouse.io"
	Match string `json:"match"` // the matching snippet, truncated
}

type Candidate struct {
	Provider   string
	Locator    json.RawMessage
	Detector   string
	Confidence int // 0–100
	Evidence   Evidence
}

// Detector finds candidate sources in documents that were already fetched.
// Detectors are pure: no network, no clock, no randomness. All of them run over
// the same few documents per target.
type Detector interface {
	Name() string
	Detect(t Target, doc Document) []Candidate
}

type Validation struct {
	Valid      bool
	Reason     string // "ok", "not_found", "empty", "name_mismatch", "weak_evidence"
	JobCount   int
	SourceName string // company name the provider reports, if any
	Confidence int    // adjusted confidence after the probe
}

// Validator probes a candidate against the provider.
// A returned error means "couldn't decide, retry later";
// Valid=false means "decided: no".
type Validator interface {
	Validate(ctx context.Context, t Target, c Candidate) (Validation, error)
}
```

Planned detectors (M7):

| Detector | Looks for | Confidence |
|----------|-----------|------------|
| `ats-link` | links/iframes/scripts to known ATS hosts (`boards.greenhouse.io/<t>`, `job-boards.greenhouse.io/<t>`, `jobs.lever.co/<t>`, `jobs.ashbyhq.com/<t>`, `careers.smartrecruiters.com/<t>`, `<t>.jobs.personio.de`, `<t>.recruitee.com`, `<t>.breezy.hr`, `apply.workable.com/<t>`) | 80 |
| `ats-embed` | embed scripts (`boards.greenhouse.io/embed/job_board/js?for=<t>`, Lever/Ashby embed snippets) | 90 |
| `jsonld` | `<script type="application/ld+json">` with `@type: JobPosting` on careers pages | 70 |
| `feed-link` | `<link rel="alternate" type="application/rss+xml|atom+xml">` on careers pages | 60 |
| `slug-guess` | no fetch evidence: guesses `<domain-label>` for each public ATS | 30 |

Validators raise or lower confidence: a board whose reported company name or
job URLs match the target domain goes up, a mismatch goes to `invalid` (the
classic case: `greenhouse:apple` isn't Apple Inc.). Promotion policy: auto-promote
at ≥ 70 after validation, `needs_review` between 40 and 69, reject below.

## Collection modes

The most important contract in the system: **what a fetch result is allowed to
mean**. Getting this wrong closes live jobs or keeps dead ones open forever.

| | `snapshot` | `incremental` | `search` |
|-|------------|---------------|----------|
| Typical sources | ATS board APIs, careers page with full listing, Personio XML | RSS/Atom, "recent jobs" feeds, APIs with `since=` | Aggregator search APIs (Adzuna, USAJOBS, Arbeitnow…) |
| A result contains | **every** open posting | changes/recent items since a cursor | the top N matches for a query |
| Absence from a result means | probably closed | nothing | nothing |
| Close a posting when | missing from ≥ 2 consecutive **complete** runs (hysteresis), guarded against mass closes | explicit removal, `valid_through` passed, or TTL since `last_seen_at` (default 30 days) | `valid_through` passed or TTL (default 14 days); never by absence |
| Cursor | none | advanced only in the finalize TX, after postings are committed | none (or page token within one run) |
| `Result.Complete` | all pages fetched and `MaxPages` not hit | reached end of feed | n/a (always false) |
| Conditional GET | ETag / Last-Modified when the provider supports it | same | rarely supported |
| Reopen | yes, if it appears again | yes | yes |
| Retention | normal | normal | usually strict (provider terms) |

Guard rails for `snapshot` (pure function, table-tested):

```go
// decideSnapshotClose is called in finalize with counts from this run.
// It returns whether closing unseen postings is allowed.
func decideSnapshotClose(complete bool, openBefore, seen, wouldClose int) (allowed bool, reason string)
```

- `complete == false` → never close (a failed page 3 of 5 isn't evidence).
- `seen == 0 && openBefore > 0` → don't close; mark run `suspect_result`. An
  empty board is more often a provider bug than a company firing every recruiter.
- `wouldClose > 50%` of `openBefore` and `openBefore ≥ 10` → don't close;
  source → `needs_review`.
- Otherwise allowed; hysteresis still requires two misses.
