// Package config reads settings from environment variables.
//
// There's no shared Config struct: each command builds the settings it needs
// with these helpers, so a CLI that only talks to Postgres doesn't fail at
// startup because NATS_URL is missing. Variable names match .env.example and
// compose.yaml.
package config

import (
	"fmt"
	"os"
)

// Required returns the value of key, or an error when it is unset or empty.
// LookupEnv is used so an explicitly empty variable counts as missing: a typo
// shows up at startup instead of silently becoming a zero value.
func Required(key string) (string, error) {
	value, ok := os.LookupEnv(key)
	if !ok || value == "" {
		return "", fmt.Errorf("config: %s is required", key)
	}
	return value, nil
}

// String returns the value of key, or fallback when it is unset or empty.
func String(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		return value
	}
	return fallback
}
