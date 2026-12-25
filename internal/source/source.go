package source

import "encoding/json"

type Kind string

const (
	KindATSBoard      Kind = "ats_board"
	KindCareersSite   Kind = "careers_site"
	KindFeed          Kind = "feed"
	KindAggregatorAPI Kind = "aggregator_api"
)

type Mode string

const (
	ModeIncremental Mode = "incremental"
	ModeSnapshot    Mode = "snapshot"
	ModeSearch      Mode = "search"
)

type Source struct {
	ID           int64
	Provider     string
	CompanyName  string
	Kind         Kind
	Mode         Mode
	Locator      json.RawMessage
	Cursor       json.RawMessage
	ETag         string
	LastModified string
}
