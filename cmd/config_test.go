package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monotek/google-health-connect-exporter/internal/collector"
	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadConfigAppliesDefaults(t *testing.T) {
	cfg, err := loadConfig(envFrom(map[string]string{
		"GOOGLE_CLIENT_ID":     "id",
		"GOOGLE_CLIENT_SECRET": "secret",
	}))
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.ListenAddress != ":8080" {
		t.Errorf("ListenAddress = %q, want :8080", cfg.ListenAddress)
	}
	if cfg.Lookback != 24*time.Hour {
		t.Errorf("Lookback = %v, want 24h", cfg.Lookback)
	}
	if cfg.PollInterval != 5*time.Minute {
		t.Errorf("PollInterval = %v, want 5m", cfg.PollInterval)
	}
	if cfg.SparseLookback != 30*24*time.Hour {
		t.Errorf("SparseLookback = %v, want 720h", cfg.SparseLookback)
	}
	if !slices.Equal(cfg.DataTypes, collector.DataTypes()) {
		t.Errorf("DataTypes = %v, want all supported", cfg.DataTypes)
	}
	if cfg.TokenFile != "token.json" {
		t.Errorf("TokenFile = %q, want token.json", cfg.TokenFile)
	}
	if cfg.APIBaseURL != "https://health.googleapis.com" {
		t.Errorf("APIBaseURL = %q", cfg.APIBaseURL)
	}
	if cfg.OAuthAuthURL != "https://accounts.google.com/o/oauth2/auth" {
		t.Errorf("OAuthAuthURL = %q", cfg.OAuthAuthURL)
	}
	if cfg.OAuthTokenURL != "https://oauth2.googleapis.com/token" {
		t.Errorf("OAuthTokenURL = %q", cfg.OAuthTokenURL)
	}
}

func TestLoadConfigReadsOverrides(t *testing.T) {
	cfg, err := loadConfig(envFrom(map[string]string{
		"GOOGLE_CLIENT_ID":       "id",
		"GOOGLE_CLIENT_SECRET":   "secret",
		"GOOGLE_REFRESH_TOKEN":   "rt",
		"GOOGLE_TOKEN_FILE":      "/data/token.json",
		"GOOGLE_HEALTH_API_URL":  "http://localhost:9999",
		"GOOGLE_OAUTH_AUTH_URL":  "http://localhost:9998/auth",
		"GOOGLE_OAUTH_TOKEN_URL": "http://localhost:9998/token",
		"LISTEN_ADDRESS":         "127.0.0.1:9100",
		"LOOKBACK":               "6h",
		"POLL_INTERVAL":          "90s",
		"SPARSE_LOOKBACK":        "168h",
		"DATA_TYPES":             "heart-rate, steps,weight",
	}))
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	want := Config{
		ClientID:       "id",
		ClientSecret:   "secret",
		RefreshToken:   "rt",
		TokenFile:      "/data/token.json",
		APIBaseURL:     "http://localhost:9999",
		OAuthAuthURL:   "http://localhost:9998/auth",
		OAuthTokenURL:  "http://localhost:9998/token",
		ListenAddress:  "127.0.0.1:9100",
		Lookback:       6 * time.Hour,
		PollInterval:   90 * time.Second,
		SparseLookback: 168 * time.Hour,
		DataTypes:      []healthapi.DataType{"heart-rate", "steps", "weight"},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("got %+v\nwant %+v", cfg, want)
	}
}

func TestLoadConfigRejectsMissingClientCredentials(t *testing.T) {
	if _, err := loadConfig(envFrom(map[string]string{"GOOGLE_CLIENT_ID": "id"})); err == nil {
		t.Error("want error when GOOGLE_CLIENT_SECRET is missing")
	}
	if _, err := loadConfig(envFrom(map[string]string{"GOOGLE_CLIENT_SECRET": "s"})); err == nil {
		t.Error("want error when GOOGLE_CLIENT_ID is missing")
	}
}

func TestLoadConfigRejectsInvalidDurations(t *testing.T) {
	for _, key := range []string{"LOOKBACK", "POLL_INTERVAL", "SPARSE_LOOKBACK"} {
		for _, v := range []string{"yesterday", "-1h", "0s"} {
			_, err := loadConfig(envFrom(map[string]string{
				"GOOGLE_CLIENT_ID": "id", "GOOGLE_CLIENT_SECRET": "s", key: v,
			}))
			if err == nil {
				t.Errorf("%s=%q: want error", key, v)
			}
		}
	}
}

func TestLoadConfigRejectsUnknownDataType(t *testing.T) {
	_, err := loadConfig(envFrom(map[string]string{
		"GOOGLE_CLIENT_ID": "id", "GOOGLE_CLIENT_SECRET": "s", "DATA_TYPES": "heart-rate,blood-pressure",
	}))
	if err == nil || !strings.Contains(err.Error(), "blood-pressure") {
		t.Errorf("want an error naming blood-pressure, got %v", err)
	}
}
