package source

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Registry holds all wired providers keyed by their canonical provider key.
type Registry struct {
	byKey map[string]Provider
}

// NewRegistry fails on duplicate keys or missing required fields so wiring
// mistakes fail at startup.
func NewRegistry(providers ...Provider) (*Registry, error) {
	byKey := make(map[string]Provider, len(providers))
	for _, p := range providers {
		key := strings.TrimSpace(p.Key)
		if key == "" {
			return nil, errors.New("source: provider key is required")
		}
		if key != strings.ToLower(key) {
			return nil, fmt.Errorf("source: provider key %q must be lowercase", p.Key)
		}
		if _, exists := byKey[key]; exists {
			return nil, fmt.Errorf("source: duplicate provider key %q", key)
		}
		if p.Fetcher == nil {
			return nil, fmt.Errorf("source: provider %q is missing a Fetcher", key)
		}
		if p.NormalizeLocator == nil {
			return nil, fmt.Errorf("source: provider %q is missing NormalizeLocator", key)
		}
		p.Key = key
		byKey[key] = p
	}
	return &Registry{byKey: byKey}, nil
}

// Get looks up a provider by key.
func (r *Registry) Get(key string) (Provider, bool) {
	if r == nil {
		return Provider{}, false
	}
	p, ok := r.byKey[strings.ToLower(strings.TrimSpace(key))]
	return p, ok
}

// All returns all registered providers sorted by Key.
func (r *Registry) All() []Provider {
	if r == nil {
		return nil
	}
	out := make([]Provider, 0, len(r.byKey))
	for _, p := range r.byKey {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Provider) int {
		return strings.Compare(a.Key, b.Key)
	})
	return out
}
