package auth

import (
	"context"
	"net/http"
	"time"

	"golang.org/x/oauth2"
)

// tokenRequestTimeout bounds one request to the OAuth token endpoint.
const tokenRequestTimeout = 20 * time.Second

// withTokenEndpointClient returns ctx carrying the HTTP client oauth2 uses
// for token requests. The client doesn't follow redirects: on a 307 or 308
// net/http would send the POST body, which holds the code, PKCE verifier,
// refresh token and client secret, to the redirect target. Google's token
// endpoint doesn't redirect.
func withTokenEndpointClient(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, &http.Client{
		Timeout:       tokenRequestTimeout,
		CheckRedirect: noRedirect,
	})
}

// noRedirect makes an http.Client return a redirect response instead of
// following it, so credentials never reach another host.
func noRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// TokenSource returns a caching token source that refreshes tok through
// cfg's token endpoint. Each refresh is bounded by a timeout, so a refresh
// that a request gave up on (see NewClient) ends, and redirects from the
// token endpoint are not followed.
func TokenSource(ctx context.Context, cfg *oauth2.Config, tok *oauth2.Token) oauth2.TokenSource {
	return cfg.TokenSource(withTokenEndpointClient(ctx), tok)
}
