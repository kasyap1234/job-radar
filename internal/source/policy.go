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

type AccessPolicy struct {
	Access          Access
	CredentialEnv   string
	Hosts           []string
	HostRate        Rate
	DailyQuota      int
	DefaultInterval time.Duration
	MinInterval     time.Duration
	MaxPages        int
	RespectRobots   bool
	Attribution     Attribution
	Retention       Retention
	TermsURL        string
	ReviewedOn      string
	Enabled         bool
}
