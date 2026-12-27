package auth_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/monotek/google-health-connect-exporter/internal/auth"
)

// fakeTokenEndpoint issues a fixed token for the code "good-code" and
// requires the PKCE verifier to be sent.
func fakeTokenEndpoint(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.Form.Get("code") != "good-code" || r.Form.Get("code_verifier") == "" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "at",
			"refresh_token": "rt",
			"token_type":    "Bearer",
			"expires_in":    3600,
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func oauthConfig(tokenURL string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     "id",
		ClientSecret: "secret",
		Endpoint:     oauth2.Endpoint{AuthURL: "https://example.invalid/auth", TokenURL: tokenURL},
		Scopes:       []string{"scope-a"},
	}
}

// browser simulates the user approving consent: it calls the redirect URL
// found in the auth URL with the given code, and the state from the auth
// URL unless state is set.
func browser(t *testing.T, code, state string) func(string) {
	return func(authURL string) {
		u, err := url.Parse(authURL)
		if err != nil {
			t.Errorf("parse auth URL: %v", err)
			return
		}
		q := u.Query()
		if state == "" {
			state = q.Get("state")
		}
		cb := q.Get("redirect_uri") + "?" + url.Values{"code": {code}, "state": {state}}.Encode()
		go func() {
			resp, err := http.Get(cb)
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
		}()
	}
}

func TestLoginExchangesCallbackCodeForToken(t *testing.T) {
	srv := fakeTokenEndpoint(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tok, err := auth.Login(ctx, oauthConfig(srv.URL), "127.0.0.1:0", browser(t, "good-code", ""))
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if tok.RefreshToken != "rt" {
		t.Errorf("RefreshToken = %q, want rt", tok.RefreshToken)
	}
}

func TestLoginRequestsOfflineAccess(t *testing.T) {
	srv := fakeTokenEndpoint(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var authURL string
	approve := browser(t, "good-code", "")
	_, err := auth.Login(ctx, oauthConfig(srv.URL), "127.0.0.1:0", func(u string) { authURL = u; approve(u) })
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	q, _ := url.Parse(authURL)
	if got := q.Query().Get("access_type"); got != "offline" {
		t.Errorf("access_type = %q, want offline (else Google issues no refresh token)", got)
	}
	if got := q.Query().Get("prompt"); got != "consent" {
		t.Errorf("prompt = %q, want consent", got)
	}
}

func TestLoginRejectsCallbackWithWrongState(t *testing.T) {
	srv := fakeTokenEndpoint(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := auth.Login(ctx, oauthConfig(srv.URL), "127.0.0.1:0", browser(t, "good-code", "forged")); err == nil {
		t.Fatal("want error for a callback whose state does not match")
	}
}

func TestLoginReportsConsentDenied(t *testing.T) {
	srv := fakeTokenEndpoint(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	deny := func(authURL string) {
		u, _ := url.Parse(authURL)
		q := u.Query()
		cb := q.Get("redirect_uri") + "?" + url.Values{"error": {"access_denied"}, "state": {q.Get("state")}}.Encode()
		go func() {
			if resp, err := http.Get(cb); err == nil {
				_ = resp.Body.Close()
			}
		}()
	}
	if _, err := auth.Login(ctx, oauthConfig(srv.URL), "127.0.0.1:0", deny); err == nil {
		t.Fatal("want error when the user denies consent")
	}
}

func TestLoginDoesNotFollowTokenEndpointRedirect(t *testing.T) {
	tokenURL, hits := redirectingTokenEndpoint(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := auth.Login(ctx, oauthConfig(tokenURL), "127.0.0.1:0", browser(t, "good-code", "")); err == nil {
		t.Error("want error when the token endpoint redirects")
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("code exchange followed the redirect: %d request(s) reached the other host", n)
	}
}

func TestSavedTokenLoadsBackAndIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "token.json")
	in := &oauth2.Token{AccessToken: "at", RefreshToken: "rt", TokenType: "Bearer"}

	if err := auth.SaveToken(path, in); err != nil {
		t.Fatalf("SaveToken: %v", err)
	}
	out, err := auth.LoadToken(path)
	if err != nil {
		t.Fatalf("LoadToken: %v", err)
	}
	if out.RefreshToken != "rt" || out.AccessToken != "at" {
		t.Errorf("loaded %+v", out)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("token file mode = %o, want 600", perm)
	}
}

func TestLoginShowsFailureInBrowserWhenExchangeFails(t *testing.T) {
	srv := fakeTokenEndpoint(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	status := make(chan int, 1)
	rejected := func(authURL string) {
		u, _ := url.Parse(authURL)
		q := u.Query()
		cb := q.Get("redirect_uri") + "?" + url.Values{"code": {"bad-code"}, "state": {q.Get("state")}}.Encode()
		go func() {
			resp, err := http.Get(cb)
			if err != nil {
				status <- 0
				return
			}
			_ = resp.Body.Close()
			status <- resp.StatusCode
		}()
	}
	if _, err := auth.Login(ctx, oauthConfig(srv.URL), "127.0.0.1:0", rejected); err == nil {
		t.Fatal("want error when the token endpoint rejects the code")
	}
	if got := <-status; got == http.StatusOK {
		t.Error("browser was told the login succeeded although the code exchange failed")
	}
}

func TestSaveTokenIsPrivateDespiteLeftoverTempFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token.json")
	if err := os.WriteFile(path+".tmp", []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := auth.SaveToken(path, &oauth2.Token{RefreshToken: "rt"}); err != nil {
		t.Fatalf("SaveToken: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("token file mode = %o, want 600", perm)
	}
}
