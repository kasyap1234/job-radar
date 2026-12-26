package source

import "encoding/json"

// Provider bundles everything the system knows about one provider.
type Provider struct {
	Key     string
	Kind    Kind
	Mode    Mode
	Policy  AccessPolicy
	Fetcher Fetcher

	// NormalizeLocator validates a raw locator and returns its canonical form
	// and unique key, e.g. {"token":" Stripe "} -> {"token":"stripe"}, "stripe".
	NormalizeLocator func(raw json.RawMessage) (canonical json.RawMessage, key string, err error)
}
