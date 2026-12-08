package ats

import "time"

type Job struct {
	ExternalID  string
	Provider    Provider
	BoardToken  string
	Company     string
	Title       string
	Location    string
	Description string
	JobURL      string
	ApplyURL    string
	PublishedAt *time.Time
	UpdatedAt   *time.Time
	FetchedAt   *time.Time
}
