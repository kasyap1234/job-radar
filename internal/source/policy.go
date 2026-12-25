package source

import "time"

type Access string

const (
	AccessPublic  Access = "public"
	AccessAPIKey  Access = "api_key"
	AccessPartner Access = "partner"
)

type Rate struct {
	Requests int
	Per      time.Duration
	Burst    int
}

type Attribution struct {
	Required bool
	Text     string
	LinkBack bool
}

type Retention struct {
	StoreDescription bool // whether job description may be stored or not
	RawFor           time.Duration
	PostingsFor      time.Duration
}
