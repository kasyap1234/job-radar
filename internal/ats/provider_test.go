package ats

import "testing"

func TestProviderValid(t *testing.T) {
	tests := []struct {
		provider Provider
		want     bool
	}{
		{Greenhouse, true},
		{Lever, true},
		{Ashby, true},
		{"linkedin", false},
		{"GREENHOUSE", false},
		{" lever ", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(string(tt.provider), func(t *testing.T) {
			if got := tt.provider.Valid(); got != tt.want {
				t.Errorf("Valid() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseProvider(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    Provider
		wantErr bool
	}{
		{"valid", "greenhouse", Greenhouse, false},
		{"uppercase", "LEVER", Lever, false},
		{"whitespace", "  ashby  ", Ashby, false},
		{"mixed case", "GreenHouse", Greenhouse, false},
		{"invalid", "linkedin", "", true},
		{"empty", "", "", true},
		{"blank", "   ", "", true},
		{"internal space", "green house", "", true},
		{"tabs and newline", "\tLever\n", Lever, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseProvider(tt.input)

			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
