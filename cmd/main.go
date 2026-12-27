// Command google-health-exporter exposes Google Health API readings as
// Prometheus metrics.
//
//	google-health-exporter [serve]   run the exporter (default)
//	google-health-exporter login     one-time OAuth login; writes the token file
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/oauth2"

	"github.com/monotek/google-health-connect-exporter/internal/auth"
	"github.com/monotek/google-health-connect-exporter/internal/collector"
	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		cfg, oc, err := setup()
		if err != nil {
			return err
		}
		return serve(ctx, cfg, oc)
	case "login":
		fs := flag.NewFlagSet("login", flag.ContinueOnError)
		listen := fs.String("listen", "127.0.0.1:8085", "loopback address for the OAuth redirect")
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		cfg, oc, err := setup()
		if err != nil {
			return err
		}
		return login(ctx, cfg, oc, *listen)
	default:
		return fmt.Errorf("unknown command %q (want serve or login)", cmd)
	}
}

func setup() (Config, *oauth2.Config, error) {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return Config{}, nil, err
	}
	// Request only the scopes the configured data types need, see
	// https://developers.google.com/health/scopes
	scopes, err := healthapi.Scopes(cfg.DataTypes)
	if err != nil {
		return Config{}, nil, err
	}
	return cfg, &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		// AuthStyleInParams: no auto-detect retry, so one refresh is one
		// request, bounded by auth.TokenSource's timeout.
		Endpoint: oauth2.Endpoint{AuthURL: cfg.OAuthAuthURL, TokenURL: cfg.OAuthTokenURL, AuthStyle: oauth2.AuthStyleInParams},
		Scopes:   scopes,
	}, nil
}

func login(ctx context.Context, cfg Config, oc *oauth2.Config, listen string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	tok, err := auth.Login(ctx, oc, listen, func(u string) {
		fmt.Fprintf(os.Stderr, "Open this URL in your browser and allow access:\n\n%s\n\n", u)
	})
	if err != nil {
		return err
	}
	if tok.RefreshToken == "" {
		return errors.New("google returned no refresh token; revoke the app's access at https://myaccount.google.com/permissions and log in again")
	}
	if err := auth.SaveToken(cfg.TokenFile, tok); err != nil {
		return fmt.Errorf("save token: %w", err)
	}
	fmt.Fprintf(os.Stderr, "Token saved to %s\n", cfg.TokenFile)
	return nil
}

func serve(ctx context.Context, cfg Config, oc *oauth2.Config) error {
	tok := &oauth2.Token{RefreshToken: cfg.RefreshToken}
	if tok.RefreshToken == "" {
		var err error
		if tok, err = auth.LoadToken(cfg.TokenFile); err != nil {
			return fmt.Errorf("no refresh token: set GOOGLE_REFRESH_TOKEN or run the login command first (%w)", err)
		}
	}
	api := healthapi.New(cfg.APIBaseURL, auth.NewClient(auth.TokenSource(ctx, oc, tok)))

	coll, err := collector.New(api, collector.Options{
		Lookback:       cfg.Lookback,
		SparseLookback: cfg.SparseLookback,
		DataTypes:      cfg.DataTypes,
		Now:            time.Now,
	})
	if err != nil {
		return err
	}
	go coll.Run(ctx, cfg.PollInterval)

	reg := prometheus.NewRegistry()
	reg.MustRegister(
		coll,
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })

	srv := &http.Server{Addr: cfg.ListenAddress, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("serving metrics", "address", cfg.ListenAddress, "version", version,
		"lookback", cfg.Lookback, "poll_interval", cfg.PollInterval)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}
