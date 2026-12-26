package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/monotek/google-health-connect-exporter/internal/auth"
)

type tokenFunc func() (*oauth2.Token, error)

func (f tokenFunc) Token() (*oauth2.Token, error) { return f() }

func TestClientSendsBearerToken(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
	}))
	defer srv.Close()

	hc := auth.NewClient(tokenFunc(func() (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: "at", TokenType: "Bearer"}, nil
	}))
	resp, err := hc.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got != "Bearer at" {
		t.Errorf("Authorization = %q, want %q", got, "Bearer at")
	}
}

func TestClientGivesUpOnStalledTokenRefreshAtRequestDeadline(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	hc := auth.NewClient(tokenFunc(func() (*oauth2.Token, error) {
		<-release // token endpoint hangs
		return nil, errors.New("too late")
	}))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid", nil)
	start := time.Now()
	_, err := hc.Do(req)
	if err == nil {
		t.Fatal("want error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want deadline exceeded", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("request returned after %v, want right at its 50ms deadline", d)
	}
}

// Requests that give up must not each leave a refresh behind: with a hanging
// token endpoint those would queue up behind each other without bound.
func TestClientSharesOneStalledTokenFetchBetweenRequests(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	defer close(release)
	hc := auth.NewClient(tokenFunc(func() (*oauth2.Token, error) {
		calls.Add(1)
		<-release
		return nil, errors.New("too late")
	}))

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid", nil)
			if _, err := hc.Do(req); err == nil {
				t.Error("want error")
			}
		})
	}
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Errorf("token fetched %d times by 4 concurrent requests, want 1", n)
	}
}

func TestClientDoesNotSendTokenAcrossRedirect(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Store(true)
		}
	}))
	defer other.Close()
	api := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer api.Close()

	hc := auth.NewClient(tokenFunc(func() (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: "secret", TokenType: "Bearer"}, nil
	}))
	resp, err := hc.Get(api.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Errorf("status = %d, want the unfollowed 302", resp.StatusCode)
	}
	if leaked.Load() {
		t.Error("access token was sent to the redirect target")
	}
}
