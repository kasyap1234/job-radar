package posting

import (
	"encoding/json"
	"time"
)

// WorkplaceType says where the work happens.
type WorkplaceType string

const (
	WorkplaceUnknown WorkplaceType = "unknown"
	WorkplaceOnsite  WorkplaceType = "onsite"
	WorkplaceHybrid  WorkplaceType = "hybrid"
	WorkplaceRemote  WorkplaceType = "remote"
)

type Location struct {
	Raw     string `json:"raw"` // exactly as the source wrote it
	City    string `json:"city,omitempty"`
	Region  string `json:"region,omitempty"`
	Country string `json:"country,omitempty"` // ISO 3166-1 alpha-2 when known
	Remote  bool   `json:"remote,omitempty"`  // "Remote - EU" style entries
}

type Compensation struct {
	Currency string  `json:"currency"` // ISO 4217
	Min      float64 `json:"min,omitempty"`
	Max      float64 `json:"max,omitempty"`
	Period   string  `json:"period"` // "year", "month", "hour"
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
