//go:build e2e

// Package e2e builds the exporter binary and runs it against a fake Google
// (OAuth and Health API): login, token file, token refresh, metrics.
package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "exporter-e2e")
	if err != nil {
		panic(err)
	}
	binary = filepath.Join(dir, "google-health-exporter")
	build := exec.Command("go", "build", "-o", binary, "../cmd")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "build failed:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

const (
	authCode     = "e2e-code"
	refreshToken = "e2e-refresh-token"
	freshToken   = "e2e-access-token-after-refresh"
)

// fakeGoogle serves the OAuth token endpoint and the Health API. The code
// exchange returns an already expired access token, so the exporter must use
// the refresh token before the API accepts its calls.
func fakeGoogle(t *testing.T) *httptest.Server {
	t.Helper()
	fixtures := map[string]string{
		"heart-rate":               `{"dataPoints":[{"heartRate":{"sampleTime":{"physicalTime":"2026-12-26T08:00:00Z"},"beatsPerMinute":"72"}}]}`,
		"daily-resting-heart-rate": `{"dataPoints":[{"dailyRestingHeartRate":{"date":{"year":2026,"month":12,"day":26},"beatsPerMinute":"58"}}]}`,
		"heart-rate-variability":   `{"dataPoints":[{"heartRateVariability":{"sampleTime":{"physicalTime":"2026-12-26T03:10:00Z"},"rootMeanSquareOfSuccessiveDifferencesMilliseconds":44.2}}]}`,
		"weight":                   `{"dataPoints":[{"weight":{"sampleTime":{"physicalTime":"2026-12-20T07:00:00Z"},"weightGrams":81250}}]}`,
		"sleep":                    `{"dataPoints":[{"sleep":{"interval":{"startTime":"2026-12-25T22:00:00Z","endTime":"2026-12-26T06:00:00Z"},"summary":{"minutesAsleep":"420","stagesSummary":[{"type":"DEEP","minutes":"70"}]}}}]}`,
	}
	// v4beta-only data types.
	beta := map[string]string{
		"speed": `{"dataPoints":[{"speed":{"sampleTime":{"physicalTime":"2026-12-26T07:00:00Z"},"millimetersPerSecond":"3100"}}]}`,
	}
	// Steps come only from reconcile: a client that summed raw list results
	// would fail here.
	reconciled := map[string]string{
		"steps":         `{"dataPoints":[{"steps":{"count":"1000"}},{"steps":{"count":"100"}}]}`,
		"nutrition-log": `{"dataPoints":[{"nutritionLog":{"energy":{"kcal":520}}},{"nutritionLog":{"energy":{"kcal":80}}}]}`,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		var resp map[string]any
		switch {
		case r.Form.Get("grant_type") == "authorization_code" && r.Form.Get("code") == authCode && r.Form.Get("code_verifier") != "":
			resp = map[string]any{"access_token": "expired", "refresh_token": refreshToken, "token_type": "Bearer", "expires_in": 1}
		case r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") == refreshToken:
			resp = map[string]any{"access_token": freshToken, "token_type": "Bearer", "expires_in": 3600}
		default:
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	api := func(fixtures map[string]string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+freshToken {
				http.Error(w, `{"error":{"code":401,"message":"bad token","status":"UNAUTHENTICATED"}}`, http.StatusUnauthorized)
				return
			}
			body, ok := fixtures[r.PathValue("type")]
			if !ok || r.URL.Query().Get("filter") == "" {
				http.Error(w, `{"error":{"code":400,"message":"unexpected request","status":"INVALID_ARGUMENT"}}`, http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		}
	}
	mux.HandleFunc("GET /v4/users/me/dataTypes/{type}/dataPoints", api(fixtures))
	mux.HandleFunc("GET /v4/users/me/dataTypes/{type}/dataPoints:reconcile", api(reconciled))
	mux.HandleFunc("GET /v4beta/users/me/dataTypes/{type}/dataPoints", api(beta))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func baseEnv(google, tokenFile string) []string {
	return []string{
		"GOOGLE_CLIENT_ID=e2e-client",
		"GOOGLE_CLIENT_SECRET=e2e-secret",
		"GOOGLE_OAUTH_AUTH_URL=" + google + "/auth",
		"GOOGLE_OAUTH_TOKEN_URL=" + google + "/token",
		"GOOGLE_HEALTH_API_URL=" + google,
		"GOOGLE_TOKEN_FILE=" + tokenFile,
		"TZ=UTC",
	}
}

func TestLoginThenServeMetrics(t *testing.T) {
	google := fakeGoogle(t)
	tokenFile := filepath.Join(t.TempDir(), "token.json")
	env := baseEnv(google.URL, tokenFile)

	login(t, env, google.URL)
	fi, err := os.Stat(tokenFile)
	if err != nil {
		t.Fatalf("token file: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("token file mode = %o, want 600", fi.Mode().Perm())
	}

	metrics := serveAndScrape(t, env)
	for _, want := range []string{
		"google_health_heart_rate_bpm 72\n",
		"google_health_resting_heart_rate_bpm 58\n",
		"google_health_hrv_rmssd_milliseconds 44.2\n",
		"google_health_steps_today 1100\n",
		`google_health_query_success{data_type="heart-rate"} 1` + "\n",
		`google_health_query_success{data_type="daily-resting-heart-rate"} 1` + "\n",
		`google_health_query_success{data_type="heart-rate-variability"} 1` + "\n",
		`google_health_query_success{data_type="steps"} 1` + "\n",
		`google_health_last_sample_timestamp_seconds{data_type="heart-rate"} 1.798272e+09` + "\n",
		"google_health_weight_grams 81250\n",
		"google_health_sleep_asleep_seconds 25200\n",
		`google_health_sleep_stage_seconds{stage="deep"} 4200` + "\n",
		"google_health_speed_meters_per_second 3.1\n",
		"google_health_nutrition_today_kilocalories 600\n",
		// No fixture: the fake API answers 400, which fails only this type.
		`google_health_query_success{data_type="blood-glucose"} 0` + "\n",
	} {
		if !strings.Contains(metrics, want) {
			t.Errorf("metrics lack %q", strings.TrimSpace(want))
		}
	}
	if t.Failed() {
		t.Logf("metrics:\n%s", metrics)
	}
}

func TestServeWithRevokedRefreshTokenReportsFailure(t *testing.T) {
	google := fakeGoogle(t)
	env := append(baseEnv(google.URL, filepath.Join(t.TempDir(), "absent.json")),
		"GOOGLE_REFRESH_TOKEN=revoked")

	metrics := serveAndScrape(t, env)
	if !strings.Contains(metrics, `google_health_query_success{data_type="heart-rate"} 0`) {
		t.Errorf("want heart-rate scrape failure, metrics:\n%s", metrics)
	}
	if strings.Contains(metrics, "google_health_heart_rate_bpm") {
		t.Error("want no heart rate value without a valid token")
	}
}

// login runs the login command and plays the browser: it reads the consent
// URL from stderr and calls the redirect URI with a code.
func login(t *testing.T, env []string, google string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "login", "-listen", "127.0.0.1:0")
	cmd.Env = env
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	var output strings.Builder
	sc := bufio.NewScanner(stderr)
	for sc.Scan() {
		line := sc.Text()
		output.WriteString(line + "\n")
		if !strings.HasPrefix(line, google+"/auth?") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("access_type") != "offline" || q.Get("code_challenge_method") != "S256" {
			t.Errorf("consent URL lacks offline access or PKCE: %s", line)
		}
		for _, s := range []string{"activity_and_fitness", "health_metrics_and_measurements", "sleep", "nutrition", "mindfulness", "ecg", "irn"} {
			if !strings.Contains(q.Get("scope"), "googlehealth."+s+".readonly") {
				t.Errorf("consent URL lacks the %s scope: %s", s, q.Get("scope"))
			}
		}
		cb := q.Get("redirect_uri") + "?" + url.Values{"code": {authCode}, "state": {q.Get("state")}}.Encode()
		resp, err := http.Get(cb)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("callback status = %d", resp.StatusCode)
		}
	}
	_, _ = io.Copy(&output, stderr)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("login failed: %v\n%s", err, output.String())
	}
}

// serveAndScrape starts the exporter, waits for its first poll and returns
// the body of a /metrics scrape.
func serveAndScrape(t *testing.T, env []string) string {
	t.Helper()
	addr := freeAddr(t)
	var logs strings.Builder
	cmd := exec.Command(binary, "serve")
	cmd.Env = append(env, "LISTEN_ADDRESS="+addr)
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("exporter output:\n%s", logs.String())
		}
	})

	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("exporter did not come up: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// The first poll runs in the background right after start.
	for {
		metrics := scrape(t, addr)
		if strings.Contains(metrics, "google_health_last_poll_timestamp_seconds") {
			return metrics
		}
		if time.Now().After(deadline) {
			t.Fatalf("no poll result before the deadline:\n%s", metrics)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func scrape(t *testing.T, addr string) string {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}
