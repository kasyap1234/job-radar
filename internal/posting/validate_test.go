package posting

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPostingValidate(t *testing.T) {
	tests := []struct {
		name    string
		edit    func(*Posting)
		wantErr string
	}{
		{name: "minimal valid posting"},
		{name: "missing ID", edit: func(p *Posting) { p.ExternalID = "" }, wantErr: "external ID"},
		{name: "blank ID", edit: func(p *Posting) { p.ExternalID = " \t" }, wantErr: "external ID"},
		{name: "missing title", edit: func(p *Posting) { p.Title = "" }, wantErr: "title"},
		{name: "blank title", edit: func(p *Posting) { p.Title = " \t" }, wantErr: "title"},
		{name: "missing URL", edit: func(p *Posting) { p.URL = "" }, wantErr: "URL"},
		{name: "blank URL", edit: func(p *Posting) { p.URL = " " }, wantErr: "URL"},
		{name: "malformed URL", edit: func(p *Posting) { p.URL = "https://example.com/%zz" }, wantErr: "url"},
		{name: "relative URL", edit: func(p *Posting) { p.URL = "/jobs/123" }, wantErr: "URL"},
		{name: "unsupported scheme", edit: func(p *Posting) { p.URL = "ftp://example.com/job" }, wantErr: "URL"},
		{name: "missing hostname", edit: func(p *Posting) { p.URL = "https://" }, wantErr: "hostname"},
		{name: "HTTP URL", edit: func(p *Posting) { p.URL = "http://example.com/job" }},
		{name: "unknown", edit: func(p *Posting) { p.WorkplaceType = WorkplaceUnknown }},
		{name: "onsite", edit: func(p *Posting) { p.WorkplaceType = WorkplaceOnsite }},
		{name: "hybrid", edit: func(p *Posting) { p.WorkplaceType = WorkplaceHybrid }},
		{name: "remote", edit: func(p *Posting) { p.WorkplaceType = WorkplaceRemote }},
		{name: "invalid workplace", edit: func(p *Posting) { p.WorkplaceType = "REMOTE" }, wantErr: "invalid workplace type"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Posting{ExternalID: "123", Title: "Engineer", URL: "https://example.com/job"}
			if tt.edit != nil {
				tt.edit(&p)
			}

			err := p.Validate()
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
