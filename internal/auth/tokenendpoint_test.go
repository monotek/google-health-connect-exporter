package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"golang.org/x/oauth2"

	"github.com/monotek/google-health-connect-exporter/internal/auth"
)

// redirectingTokenEndpoint answers every token request with a 307 to another
// server, which with a redirect-following client would receive the POST body
// (code, PKCE verifier, refresh token, client secret) again. It returns the
// token endpoint's URL and a counter of requests that reached the other server.
func redirectingTokenEndpoint(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"at","refresh_token":"rt","token_type":"Bearer","expires_in":3600}`))
	}))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/token", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &hits
}

func TestTokenSourceDoesNotFollowTokenEndpointRedirect(t *testing.T) {
	tokenURL, hits := redirectingTokenEndpoint(t)

	ts := auth.TokenSource(context.Background(), oauthConfig(tokenURL), &oauth2.Token{RefreshToken: "rt"})
	if _, err := ts.Token(); err == nil {
		t.Error("want error when the token endpoint redirects")
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("refresh followed the redirect: %d request(s) reached the other host", n)
	}
}
