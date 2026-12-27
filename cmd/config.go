package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2/google"

	"github.com/monotek/google-health-connect-exporter/internal/collector"
	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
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
	// SparseLookback is the lookback for data recorded now and then.
	SparseLookback time.Duration
	// DataTypes are the data types to poll, all supported ones by default.
	DataTypes []healthapi.DataType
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
	if cfg.SparseLookback, err = positive("SPARSE_LOOKBACK", "720h"); err != nil {
		return Config{}, err
	}
	if cfg.DataTypes, err = dataTypes(getenv("DATA_TYPES")); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// dataTypes parses a comma-separated list of data types; empty means all.
func dataTypes(list string) ([]healthapi.DataType, error) {
	if strings.TrimSpace(list) == "" {
		return collector.DataTypes(), nil
	}
	supported := collector.DataTypes()
	var out []healthapi.DataType
	for _, s := range strings.Split(list, ",") {
		dt := healthapi.DataType(strings.TrimSpace(s))
		if !slices.Contains(supported, dt) {
			return nil, fmt.Errorf("DATA_TYPES: unsupported data type %q", dt)
		}
		out = append(out, dt)
	}
	return out, nil
}
