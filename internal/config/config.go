// Package config loads service configuration from environment variables.
//
// The variable names match .env.example and compose.yaml:
// API_ADDR, DATABASE_URL, REDIS_ADDR, NATS_URL, COMPANIES_FILE, LOG_LEVEL.
package config

import (
	"fmt"
	"os"
)

// Config holds the settings shared by the services. Each service only reads
// the fields it actually needs.
type Config struct {
	APIAddr       string
	DatabaseURL   string
	RedisAddr     string
	NATSURL       string
	CompaniesFile string
	LogLevel      string
}

// NewConfig reads configuration from the environment. It fails fast if a
// required variable is missing, so a typo shows up at startup instead of
// silently becoming a zero value.
func NewConfig() (*Config, error) {
	databaseURL, err := requiredEnv("DATABASE_URL")
	if err != nil {
		return nil, err
	}

	redisAddr, err := requiredEnv("REDIS_ADDR")
	if err != nil {
		return nil, err
	}

	natsURL, err := requiredEnv("NATS_URL")
	if err != nil {
		return nil, err
	}

	companiesFile, err := requiredEnv("COMPANIES_FILE")
	if err != nil {
		return nil, err
	}

	return &Config{
		APIAddr:       getEnv("API_ADDR", ":8080"),
		DatabaseURL:   databaseURL,
		RedisAddr:     redisAddr,
		NATSURL:       natsURL,
		CompaniesFile: companiesFile,
		LogLevel:      getEnv("LOG_LEVEL", "info"),
	}, nil
}

// requiredEnv returns the value of key or an error when it is unset or empty.
// LookupEnv is used so an explicitly empty variable is treated as missing.
func requiredEnv(key string) (string, error) {
	value, ok := os.LookupEnv(key)
	if !ok || value == "" {
		return "", fmt.Errorf("config: %s is required", key)
	}
	return value, nil
}

// getEnv returns the value of key, or fallback when it is unset or empty.
func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		return value
	}
	return fallback

}
