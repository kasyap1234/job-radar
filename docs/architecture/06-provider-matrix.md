# 06 — Provider capability matrix

What we know about each provider: how to reach it, what it requires, how it
pages, how fast we may call it, and what its results mean for posting
lifecycle.

**Confidence levels** (column "Status"):

- **probed** — endpoint called on 2026-12-09 from this repo and the response
  shape checked. Still needs fixtures and a terms review before the provider is
  `Enabled`.
- **documented** — public, official documentation exists, not yet probed here.
- **unverified** — from general knowledge only. Must be probed and its terms
  read before any code is written.

Nothing here is legal advice. Every provider gets a terms-of-service review
before `Enabled: true`, with the date recorded in `AccessPolicy.ReviewedOn`.
Rate limits below are **our** self-imposed defaults unless marked "provider
limit". Where a provider publishes no limit, we stay conservative.

## ATS public board APIs (snapshot)

These are endpoints the ATS vendors publish so companies can embed their job
boards on their own sites. Unauthenticated, read-only, and they return the full
list of published postings, so they're `snapshot` sources.

| Provider | Endpoint | Status | Auth | Pagination | Our default rate | Conditional GET | Lifecycle | Notes |
|----------|----------|--------|------|------------|------------------|-----------------|-----------|-------|
| `greenhouse` | `GET boards-api.greenhouse.io/v1/boards/{token}/jobs?content=true` | probed (Stripe: 738 jobs, 450 KB without content) | none | none, single response | 5 req/s host | yes, weak `ETag` observed | snapshot | IDs are integers → store as text. `location.name` is a single string. `?content=true` adds HTML-escaped descriptions (large). Token is the slug in `job-boards.greenhouse.io/{token}`. |
| `lever` | `GET api.lever.co/v0/postings/{site}?mode=json&skip={n}&limit={n}` | probed (shape); `spotify` returned `[]` | none | `skip`/`limit` offset paging | 2 req/s host | not observed | snapshot (offset paging can skip during concurrent edits → hysteresis) | EU-hosted accounts use `api.eu.lever.co`. Fields: `text` (title), `categories.location`, `workplaceType`, `hostedUrl`, `applyUrl`, `createdAt` (ms epoch). An empty array is ambiguous: a real empty board or a wrong host. |
| `ashby` | `GET api.ashbyhq.com/posting-api/job-board/{board}?includeCompensation=true` | probed (Linear: 450 KB) | none | none | 2 req/s host | not observed | snapshot | Has `isListed`, `isRemote`, `workplaceType`, `secondaryLocations`, `descriptionHtml/Plain`, optional compensation. Skip `isListed=false`. |
| `smartrecruiters` | `GET api.smartrecruiters.com/v1/companies/{id}/postings?offset={n}&limit=100` | probed | none for the public Posting API | `offset`/`limit` (max 100), `totalFound` | 2 req/s host | unknown | snapshot (complete when `offset+len ≥ totalFound`) | Description needs a second call per posting (`/postings/{id}`) → fetch details only for new/changed IDs to save requests. |
| `personio` | `GET {company}.jobs.personio.de/xml` (also `.com`) | probed (XML, `<workzag-jobs>`) | none | none | 1 req/s host | unknown | snapshot | XML, multiple `<office>` elements, `<jobDescriptions>` sections. Two TLDs. |
| `breezy` | `GET {company}.breezy.hr/json` | probed | none | none | 1 req/s host | unknown | snapshot | Fields: `name`, `location(s)`, `type`, `salary`, `published_date`, `url`. |
| `recruitee` | `GET {company}.recruitee.com/api/offers/` | unverified (probe with `recruitee` 404'd: needs a real customer subdomain) | none | none | 1 req/s host | unknown | snapshot | Verify with a known customer during M6. |
| `workable` | `GET apply.workable.com/api/v1/widget/accounts/{subdomain}` (widget) | unverified (probe 404'd) | none for widget; official API needs an account token | unknown | 1 req/s host | unknown | snapshot | The official Workable API is per-customer. Only the public widget endpoint is in scope, if it exists in a usable form. |
| `teamtailor` | Teamtailor API (JSON:API) | documented | **API key issued by the customer** | `page[size]`, `page[number]` | provider limit per key | — | snapshot | Not usable without each company's key → `Enabled: false`. Their public career sites may expose JSON-LD (covered by `jsonld`). |
| `workday` | Career sites on `*.myworkdayjobs.com` | unverified | — | — | — | — | — | **Out of scope.** No public, documented job API. The JSON the career site calls is an internal endpoint. We don't integrate undocumented internal APIs. Use JSON-LD or sitemaps on the company's own site if present and allowed by robots.txt. |
| `icims`, `taleo`, `successfactors` | Various | unverified | partner feeds | — | — | — | — | **Out of scope** except via JSON-LD on company sites, or a partner feed agreement (`AccessPartner`, disabled until signed). |

## Company websites and feeds

| Provider | What | Status | Auth | Pagination | Our default rate | Lifecycle | Notes |
|----------|------|--------|------|------------|------------------|-----------|-------|
| `jsonld` | schema.org `JobPosting` in `<script type="application/ld+json">` on a careers listing and/or detail pages | documented (schema.org, Google Search docs) | none | listing page links → detail pages; cap at `MaxPages` (e.g. 200) | 1 req/s per host, robots.txt **required** | snapshot when the listing is complete and within `MaxPages`; otherwise incremental with TTL | Uses `identifier`, `title`, `datePosted`, `validThrough`, `jobLocation`, `jobLocationType: TELECOMMUTE`, `baseSalary`, `hiringOrganization`. `validThrough` gives explicit expiry. Sitemaps (`sitemap.xml` with job URLs) can replace listing crawl. |
| `rss` | RSS 2.0 / Atom feeds of postings | documented (formats) | none | none (feed = most recent N items) | 1 req/s host, robots.txt respected | incremental, TTL close (30 days without being seen), or snapshot if the feed is known to be complete | `guid`/`id` is the external ID; fall back to link hash. Conditional GET usually supported. |
| `xmlfeed` | Job-board XML feeds companies publish (Indeed-style `<source><job>` format) | documented (format widely used) | none for public feeds | none | 1 req/s host | snapshot (these feeds are meant to be complete) | Same parser handles most variants with field mapping per feed. |

## Aggregator and search APIs (search mode)

Aggregators return **bounded search results**: the top N matches for a query.
Absence means nothing, so postings close only by `valid_through` or TTL. Their
terms are where most of the compliance work is: attribution, redistribution
limits and retention.

| Provider | Endpoint | Status | Auth | Pagination | Limits | Attribution / terms (as published) | Lifecycle | Retention default |
|----------|----------|--------|------|------------|--------|------------------------------------|-----------|-------------------|
| `adzuna` | `GET api.adzuna.com/v1/api/jobs/{country}/search/{page}?app_id&app_key&what&where` | documented | **app_id + app_key** (free registration) | page number in path, `results_per_page` | provider limit per key (check dashboard; daily and per-minute caps) | Attribution required ("Jobs by Adzuna" with link). Results link to Adzuna redirect URLs. | search | 14 days, no description stored until terms say otherwise |
| `usajobs` | `GET data.usajobs.gov/api/search` | documented | **API key + `User-Agent` set to the registered email** (`Authorization-Key` header) | `Page`, `ResultsPerPage` (max 500) | provider limit (documented per key) | Public US government data. | search (has `ApplicationCloseDate` → `valid_through`) | normal |
| `arbeitnow` | `GET www.arbeitnow.com/api/job-board-api?page={n}` | probed (300/page, `links.next`) | none | `page`, follow `links.next` | 1 req/min, hourly at most ("updated every hour") | Terms in response `meta.terms`: free, don't abuse, link back appreciated, **commercial use: contact them**. | incremental (ordered by `created_at`) | 30 days |
| `remotive` | `GET remotive.com/api/remote-jobs` | probed | none | none (`limit`) | **provider asks max ~4 requests/day** | Response legal notice: link back + credit required; **jobs are delayed 24h; must not be submitted to other job sites** (Google Jobs, LinkedIn…). | search | per terms; `Enabled: false` until reviewed |
| `remoteok` | `GET remoteok.com/api` | probed | none | none | 1 req/hour | First array element is a legal notice: **link back (followed) and credit required, or access is suspended**. | search | per terms; `Enabled: false` until reviewed |
| `themuse` | `GET www.themuse.com/api/public/jobs?page={n}` | probed → **403 with an HTML page** | API key optional (documented) | `page` | provider limit | — | search | **Blocked from this network.** Per our rules: don't retry or evade. Re-check only with an official key. |
| `hn-whoishiring` | HN Algolia API (`hn.algolia.com/api/v1/...`) for monthly "Who is hiring?" threads | probed | none | `page`, `hitsPerPage` | 1 req/s | Public API; comments are free text (needs extraction, low structure). | incremental (one thread per month) | normal; very low trust fields |
| `indeed`, `linkedin`, `glassdoor` | — | — | — | — | — | No public job-search API for this use, and their terms prohibit scraping. | — | **Out of scope.** |

## Defaults derived from the matrix

| Kind | Default interval | Min interval | Max pages | Robots | Notes |
|------|------------------|--------------|-----------|--------|-------|
| `ats_board` | 60 min | 10 min | 50 | not applied (documented API) | Adaptive later: boards that change rarely move to 3–6 h |
| `careers_site` | 6 h | 1 h | 200 | **required** | Heaviest on the company's own server; be gentle |
| `feed` | 60 min | 15 min | 1 | respected | Conditional GET |
| `aggregator_api` | from quota (e.g. 4/day for Remotive) | per terms | per terms | n/a | Quota checked before the run starts |

## Adding a provider (checklist)

1. Probe by hand with `curl` (or `make probe` once the script knows it) and
   save 2–3 real responses as fixtures under `internal/provider/<key>/testdata/`
   (including an empty board and an error response).
2. Read the terms. Fill in `AccessPolicy` (access, limits, attribution,
   retention, `TermsURL`, `ReviewedOn`). If the terms forbid our use, stop here
   and record that in this matrix.
3. Implement `Fetcher` and `NormalizeLocator` (and `Validator` if discovery
   should find it), table-tested against fixtures with `httptest`.
4. Add a detector rule if the provider has recognizable URLs/embeds.
5. Add a row here with status `probed`, then `Enabled: true` in code.
