package posting

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPostingContentHash(t *testing.T) {
	base := Posting{
		ExternalID:   "123",
		Title:        "Engineer",
		CompanyName:  "Example",
		URL:          "https://example.com/job",
		Description:  "Build software",
		Locations:    []Location{{City: "Hyderabad"}},
		Compensation: &Compensation{Currency: "INR", Min: 100, Max: 200, Period: "year"},
		Raw:          json.RawMessage(`{"id":123,"title":"Engineer"}`),
		UpdatedAt:    time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
	}
	want, err := base.ContentHash()
	require.NoError(t, err)

	tests := []struct {
		name    string
		edit    func(*Posting)
		changed bool
	}{
		{name: "identical"},
		{name: "external ID", edit: func(p *Posting) { p.ExternalID = "456" }},
		{name: "raw payload", edit: func(p *Posting) { p.Raw = json.RawMessage(`{"extra":true}`) }},
		{name: "raw key order", edit: func(p *Posting) { p.Raw = json.RawMessage(`{"title":"Engineer","id":123}`) }},
		{name: "updated timestamp", edit: func(p *Posting) { p.UpdatedAt = p.UpdatedAt.Add(time.Hour) }},
		{name: "title", edit: func(p *Posting) { p.Title = "Senior Engineer" }, changed: true},
		{name: "description", edit: func(p *Posting) { p.Description = "Build services" }, changed: true},
		{name: "location", edit: func(p *Posting) { p.Locations = []Location{{City: "Pune"}} }, changed: true},
		{name: "workplace", edit: func(p *Posting) { p.WorkplaceType = WorkplaceRemote }, changed: true},
		{name: "URL", edit: func(p *Posting) { p.URL = "https://example.com/other" }, changed: true},
		{name: "compensation", edit: func(p *Posting) { c := *p.Compensation; c.Max = 300; p.Compensation = &c }, changed: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := base
			if tt.edit != nil {
				tt.edit(&p)
			}
			got, err := p.ContentHash()
			require.NoError(t, err)
			if tt.changed {
				require.NotEqual(t, want, got)
				return
			}
			require.Equal(t, want, got)
		})
	}
}

func TestPostingContentHashDoesNotMutate(t *testing.T) {
	p := Posting{
		ExternalID: "123",
		Raw:        json.RawMessage(`{"id":123}`),
		UpdatedAt:  time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
	}
	before, err := json.Marshal(p)
	require.NoError(t, err)
	_, err = p.ContentHash()
	require.NoError(t, err)
	after, err := json.Marshal(p)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestPostingContentHashMarshalError(t *testing.T) {
	p := Posting{Compensation: &Compensation{Min: math.NaN()}}
	got, err := p.ContentHash()
	require.ErrorContains(t, err, "marshal posting content")
	var unsupported *json.UnsupportedValueError
	require.ErrorAs(t, err, &unsupported)
	require.Equal(t, [32]byte{}, got)
}
