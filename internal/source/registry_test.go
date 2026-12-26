package source

import (
	"context"
	"encoding/json"
	"testing"
)

type stubFetcher struct{}

func (stubFetcher) Fetch(context.Context, Source, func(context.Context, Page) error) (Result, error) {
	return Result{}, nil
}

func stubNormalizeLocator(raw json.RawMessage) (json.RawMessage, string, error) {
	return raw, "stub", nil
}

func TestNewRegistry_ValidAndSorted(t *testing.T) {
	reg, err := NewRegistry(
		Provider{Key: "lever", Kind: KindATSBoard, Mode: ModeSnapshot, Fetcher: stubFetcher{}, NormalizeLocator: stubNormalizeLocator},
		Provider{Key: "ashby", Kind: KindATSBoard, Mode: ModeSnapshot, Fetcher: stubFetcher{}, NormalizeLocator: stubNormalizeLocator},
		Provider{Key: "greenhouse", Kind: KindATSBoard, Mode: ModeSnapshot, Fetcher: stubFetcher{}, NormalizeLocator: stubNormalizeLocator},
	)
	if err != nil {
		t.Fatalf("NewRegistry returned unexpected error: %v", err)
	}

	got, ok := reg.Get("greenhouse")
	if !ok || got.Key != "greenhouse" {
		t.Fatalf("Get(greenhouse) = (%+v, %v), want key greenhouse", got, ok)
	}
	if _, ok := reg.Get("unknown"); ok {
		t.Fatal("Get(unknown) = true, want false")
	}

	all := reg.All()
	wantKeys := []string{"ashby", "greenhouse", "lever"}
	if len(all) != len(wantKeys) {
		t.Fatalf("len(All()) = %d, want %d", len(all), len(wantKeys))
	}
	for i, want := range wantKeys {
		if all[i].Key != want {
			t.Errorf("All()[%d].Key = %q, want %q", i, all[i].Key, want)
		}
	}
}

func TestNewRegistry_RejectsInvalidProviders(t *testing.T) {
	tests := []struct {
		name      string
		providers []Provider
	}{
		{
			name: "empty key",
			providers: []Provider{
				{Key: "", Fetcher: stubFetcher{}, NormalizeLocator: stubNormalizeLocator},
			},
		},
		{
			name: "duplicate key",
			providers: []Provider{
				{Key: "greenhouse", Fetcher: stubFetcher{}, NormalizeLocator: stubNormalizeLocator},
				{Key: "greenhouse", Fetcher: stubFetcher{}, NormalizeLocator: stubNormalizeLocator},
			},
		},
		{
			name: "missing fetcher",
			providers: []Provider{
				{Key: "greenhouse", Fetcher: nil, NormalizeLocator: stubNormalizeLocator},
			},
		},
		{
			name: "missing normalize locator",
			providers: []Provider{
				{Key: "greenhouse", Fetcher: stubFetcher{}, NormalizeLocator: nil},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewRegistry(tc.providers...); err == nil {
				t.Fatalf("NewRegistry(%s) succeeded, want error", tc.name)
			}
		})
	}
}
