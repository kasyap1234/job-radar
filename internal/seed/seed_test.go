package seed

import (
	"os"
	"strings"
	"testing"

	"github.com/kasyap1234/job-radar/internal/ats"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []Entry
		wantErr []string // substrings that must all appear in the error
	}{
		{
			name: "valid entries are trimmed and providers normalized",
			input: `companies:
  - { name: " Stripe ", ats: Greenhouse, token: " stripe " }
  - { name: Linear, ats: ashby, token: linear }`,
			want: []Entry{
				{Name: "Stripe", Provider: ats.Greenhouse, Token: "stripe"},
				{Name: "Linear", Provider: ats.Ashby, Token: "linear"},
			},
		},
		{
			name: "same company on two providers is allowed",
			input: `companies:
  - { name: Acme, ats: greenhouse, token: acme }
  - { name: Acme, ats: lever, token: acme }`,
			want: []Entry{
				{Name: "Acme", Provider: ats.Greenhouse, Token: "acme"},
				{Name: "Acme", Provider: ats.Lever, Token: "acme"},
			},
		},
		{
			name: "all problems are reported together",
			input: `companies:
  - { name: A, ats: workday, token: a }
  - { name: "", ats: lever, token: b }
  - { name: C, ats: lever, token: "" }`,
			wantErr: []string{"entry 1", `invalid provider "workday"`, "entry 2: name is required", "entry 3", "token is required"},
		},
		{
			name: "duplicate provider/token",
			input: `companies:
  - { name: Stripe, ats: greenhouse, token: stripe }
  - { name: Stripe Inc, ats: greenhouse, token: stripe }`,
			wantErr: []string{"entry 2", "duplicate of entry 1"},
		},
		{
			name:    "unknown field is a typo, not ignored",
			input:   "companies:\n  - { name: A, ats: lever, tokne: a }",
			wantErr: []string{"tokne"},
		},
		{
			name:    "empty file",
			input:   "",
			wantErr: []string{"file is empty"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tt.input))

			if len(tt.wantErr) > 0 {
				if err == nil {
					t.Fatalf("Parse() error = nil, want error containing %q", tt.wantErr)
				}
				for _, s := range tt.wantErr {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("error %q does not contain %q", err, s)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d entries, want %d: %+v", len(got), len(tt.want), got)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("entry %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

// The real seed file must always parse; CI catches a bad edit before anyone runs an import.
func TestParseRepoSeedFile(t *testing.T) {
	f, err := os.Open("../../configs/companies.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	entries, err := Parse(f)
	if err != nil {
		t.Fatalf("configs/companies.yaml: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("configs/companies.yaml has no entries")
	}
}

func TestNormalizeName(t *testing.T) {
	tests := map[string]string{
		"Grafana Labs":      "grafana labs",
		"  Grafana   Labs ": "grafana labs",
		"GRAFANA\tLABS":     "grafana labs",
	}
	for in, want := range tests {
		if got := normalizeName(in); got != want {
			t.Errorf("normalizeName(%q) = %q, want %q", in, got, want)
		}
	}
}
