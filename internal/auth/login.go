// Package auth runs the one-time OAuth login and stores the resulting token.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

type result struct {
	tok *oauth2.Token
	err error
}

// Login runs the OAuth authorization-code flow with PKCE and a loopback
// redirect on listenAddr (e.g. "127.0.0.1:8085"). It passes the consent URL
// to openBrowser and returns the token once the browser comes back to the
// redirect. cfg.RedirectURL is set from the listener; cfg is not modified.
func Login(ctx context.Context, cfg *oauth2.Config, listenAddr string, openBrowser func(string)) (*oauth2.Token, error) {
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen for OAuth callback: %w", err)
	}
	defer func() { _ = ln.Close() }()

	c := *cfg
	c.RedirectURL = "http://" + ln.Addr().String() + "/callback"
	state := rand.Text()
	verifier := oauth2.GenerateVerifier()

	results := make(chan result, 1)
	var once sync.Once
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		handled := false
		once.Do(func() {
			handled = true
			// Exchange before answering, so the browser shows the real outcome.
			res := exchange(ctx, &c, r.URL.Query(), state, verifier)
			if res.err != nil {
				http.Error(w, res.err.Error(), http.StatusBadRequest)
			} else {
				_, _ = fmt.Fprintln(w, "Login complete. You can close this tab.")
			}
			results <- res
		})
		if !handled {
			http.Error(w, "login already handled", http.StatusConflict)
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	openBrowser(c.AuthCodeURL(state,
		oauth2.AccessTypeOffline,                    // ask for a refresh token
		oauth2.SetAuthURLParam("prompt", "consent"), // re-issue it on every login
		oauth2.S256ChallengeOption(verifier),
	))

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-results:
		// The handler sends the result before its response is flushed; a
		// graceful shutdown lets the browser receive the page first. Without
		// keep-alives, and with a short bound for idle preconnect sockets.
		srv.SetKeepAlivesEnabled(false)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return res.tok, res.err
	}
}

// exchange checks the callback parameters and trades the code for a token.
func exchange(ctx context.Context, c *oauth2.Config, q url.Values, state, verifier string) result {
	switch {
	case q.Get("state") != state:
		return result{err: errors.New("OAuth callback state does not match; login aborted")}
	case q.Get("error") != "":
		return result{err: fmt.Errorf("authorization failed: %s", q.Get("error"))}
	case q.Get("code") == "":
		return result{err: errors.New("OAuth callback has no code")}
	}
	tok, err := c.Exchange(withTokenEndpointClient(ctx), q.Get("code"), oauth2.VerifierOption(verifier))
	if err != nil {
		return result{err: fmt.Errorf("exchange authorization code: %w", err)}
	}
	return result{tok: tok}
}

// SaveToken writes tok as JSON to path, readable by the owner only.
func SaveToken(path string, tok *oauth2.Token) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(tok, "", "  ")
	if err != nil {
		return err
	}
	// CreateTemp makes a new file with mode 0600, so no leftover file can
	// give the token wider permissions.
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }() // fails harmlessly after the rename
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// LoadToken reads a token written by SaveToken.
func LoadToken(path string) (*oauth2.Token, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var tok oauth2.Token
	if err := json.Unmarshal(data, &tok); err != nil {
		return nil, fmt.Errorf("parse token file %s: %w", path, err)
	}
	return &tok, nil
}
