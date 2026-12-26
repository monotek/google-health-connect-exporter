package auth

import (
	"fmt"
	"net/http"
	"sync"

	"golang.org/x/oauth2"
)

// NewClient returns an HTTP client that authorizes requests with ts.
//
// Unlike oauth2.NewClient, a request gives up when its own context ends even
// while ts is still refreshing the token: oauth2 refreshes outside the
// request's context and serializes refreshes, so one stalled token endpoint
// would otherwise hold every request past its deadline. Concurrent requests
// share one token fetch, so requests that gave up leave at most one fetch
// behind. ts should cache tokens (oauth2.ReuseTokenSource) and bound its
// refresh time.
//
// The client doesn't follow redirects: the transport would add the token to
// every hop, and the Google Health API doesn't redirect.
func NewClient(ts oauth2.TokenSource) *http.Client {
	return &http.Client{
		Transport: &transport{ts: ts, base: http.DefaultTransport},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// transport adds the bearer token to each request.
type transport struct {
	ts   oauth2.TokenSource
	base http.RoundTripper

	mu     sync.Mutex
	flight *tokenFetch // the fetch in progress, if any
}

// tokenFetch is one call of ts.Token; res is set before done is closed.
type tokenFetch struct {
	done chan struct{}
	res  struct {
		tok *oauth2.Token
		err error
	}
}

// fetch returns the token fetch in progress, starting one if there is none.
func (t *transport) fetch() *tokenFetch {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.flight == nil {
		f := &tokenFetch{done: make(chan struct{})}
		t.flight = f
		go func() {
			f.res.tok, f.res.err = t.ts.Token()
			t.mu.Lock()
			t.flight = nil
			t.mu.Unlock()
			close(f.done)
		}()
	}
	return t.flight
}

// RoundTrip implements http.RoundTripper.
func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	closeBody := func() {
		if req.Body != nil {
			_ = req.Body.Close() // RoundTrip must close the body, also on error
		}
	}
	f := t.fetch()
	select {
	case <-req.Context().Done():
		closeBody()
		return nil, req.Context().Err()
	case <-f.done:
	}
	if f.res.err != nil {
		closeBody()
		return nil, fmt.Errorf("get OAuth token: %w", f.res.err)
	}
	r := req.Clone(req.Context()) // RoundTrip must not modify req
	f.res.tok.SetAuthHeader(r)
	return t.base.RoundTrip(r)
}
