package main

import (
	"errors"
	"fmt"
	"time"

	"golang.org/x/oauth2/google"
)

// Config holds the exporter settings, read from environment variables.
type Config struct {
	ClientID      string
	ClientSecret  string
	RefreshToken  string // optional: falls back to TokenFile
	TokenFile     string
	APIBaseURL    string
	OAuthAuthURL  string // overridable for end-to-end tests
	OAuthTokenURL string
	ListenAddress string
	Lookback      time.Duration
	PollInterval  time.Duration
}

func loadConfig(getenv func(string) string) (Config, error) {
	envOr := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}
	cfg := Config{
		ClientID:      getenv("GOOGLE_CLIENT_ID"),
		ClientSecret:  getenv("GOOGLE_CLIENT_SECRET"),
		RefreshToken:  getenv("GOOGLE_REFRESH_TOKEN"),
		TokenFile:     envOr("GOOGLE_TOKEN_FILE", "token.json"),
		APIBaseURL:    envOr("GOOGLE_HEALTH_API_URL", "https://health.googleapis.com"),
		OAuthAuthURL:  envOr("GOOGLE_OAUTH_AUTH_URL", google.Endpoint.AuthURL),
		OAuthTokenURL: envOr("GOOGLE_OAUTH_TOKEN_URL", google.Endpoint.TokenURL),
		ListenAddress: envOr("LISTEN_ADDRESS", ":8080"),
	}
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return Config{}, errors.New("GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET must be set")
	}
	positive := func(key, def string) (time.Duration, error) {
		d, err := time.ParseDuration(envOr(key, def))
		if err != nil || d <= 0 {
			return 0, fmt.Errorf("%s must be a positive duration such as %s, got %q", key, def, getenv(key))
		}
		return d, nil
	}
	var err error
	if cfg.Lookback, err = positive("LOOKBACK", "24h"); err != nil {
		return Config{}, err
	}
	if cfg.PollInterval, err = positive("POLL_INTERVAL", "5m"); err != nil {
		return Config{}, err
	}
	return cfg, nil
}
