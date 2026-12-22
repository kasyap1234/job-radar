package source

import (
	"encoding/json"

	"github.com/kasyap1234/job-radar/internal/posting"
)

type Page struct {
	Postings []posting.Posting
	Removed  []string
}

type Result struct {
	Complete     bool
	NotModified  bool
	NextCursor   json.RawMessage
	ETag         string
	LastModified string
	Requests     int
}
