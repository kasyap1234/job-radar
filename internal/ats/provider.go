package ats

import (
	"fmt"
	"strings"
)

type Provider string

const (
	Greenhouse Provider = "greenhouse"
	Lever      Provider = "lever"
	Ashby      Provider = "ashby"
)

func (p Provider) Valid() bool {
	switch p {
	case Greenhouse, Lever, Ashby:
		return true
	default:
		return false
	}
}

func ParseProvider(raw string) (Provider, error) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	provider := Provider(lower)
	if !provider.Valid() {
		return "", fmt.Errorf("invalid provider %q", raw)
	}
	return provider, nil

}
