package healthapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
)

var since = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

// fakeAPI serves one response per path and records the last request.
type fakeAPI struct {
	t     *testing.T
	pages map[string]string // "path?pageToken" -> JSON body
	last  *http.Request
}

func newFakeAPI(t *testing.T, pages map[string]string) (*fakeAPI, *healthapi.Client) {
	f := &fakeAPI{t: t, pages: pages}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, healthapi.New(srv.URL, srv.Client())
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.last = r
	body, ok := f.pages[r.URL.Path+"?"+r.URL.Query().Get("pageToken")]
	if !ok {
		http.Error(w, `{"error":{"code":404,"message":"no fixture","status":"NOT_FOUND"}}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(body))
}

func TestLatestHeartRateReadsNewestPointInWindow(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate/dataPoints?": `{"dataPoints":[{
			"name":"users/me/dataTypes/heart-rate/dataPoints/hr-1",
			"dataSource":{"recordingMethod":"ACTIVELY_MEASURED"},
			"heartRate":{"sampleTime":{"physicalTime":"2026-12-26T08:00:00Z","utcOffset":"0s"},
				"beatsPerMinute":"72","metadata":{"sensorLocation":"WRIST"}}}]}`,
	})

	s, ok, err := c.LatestHeartRate(context.Background(), since)
	if err != nil || !ok {
		t.Fatalf("LatestHeartRate: ok=%v err=%v", ok, err)
	}
	if s.Value != 72 || !s.Time.Equal(time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("got %+v", s)
	}
	q := f.last.URL.Query()
	if got, want := q.Get("filter"), `heart_rate.sample_time.physical_time >= "2026-12-25T10:00:00Z"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
	if q.Get("pageSize") != "1" {
		t.Errorf("pageSize = %q, want 1 (API returns newest first)", q.Get("pageSize"))
	}
}

func TestLatestHeartRateReportsNoDataInWindow(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate/dataPoints?": `{}`,
	})
	_, ok, err := c.LatestHeartRate(context.Background(), since)
	if err != nil || ok {
		t.Errorf("want ok=false and no error, got ok=%v err=%v", ok, err)
	}
}

func TestAPIErrorIncludesStatusAndMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":403,"message":"Request is missing required scope.","status":"PERMISSION_DENIED"}}`))
	}))
	defer srv.Close()

	_, _, err := healthapi.New(srv.URL, srv.Client()).LatestHeartRate(context.Background(), since)
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"heart-rate", "403", "missing required scope"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestLatestRestingHeartRateUsesDateFilter(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/daily-resting-heart-rate/dataPoints?": `{"dataPoints":[{
			"dailyRestingHeartRate":{"date":{"year":2026,"month":12,"day":26},
				"dailyRestingHeartRateMetadata":{"calculationMethod":"WITH_SLEEP"},"beatsPerMinute":"58"}}]}`,
	})

	s, ok, err := c.LatestRestingHeartRate(context.Background(), since)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if s.Value != 58 || s.Time.Format(time.DateOnly) != "2026-12-26" {
		t.Errorf("got %+v", s)
	}
	if got, want := f.last.URL.Query().Get("filter"), `daily_resting_heart_rate.date >= "2026-12-25"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
}

func TestLatestHRVReadsRMSSD(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate-variability/dataPoints?": `{"dataPoints":[{
			"heartRateVariability":{"sampleTime":{"physicalTime":"2026-12-26T03:10:00Z"},
				"rootMeanSquareOfSuccessiveDifferencesMilliseconds":44.2,
				"metadata":{"highFrequencyPower":538.6}}}]}`,
	})

	s, ok, err := c.LatestHRV(context.Background(), since)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if s.Value != 44.2 || !s.Time.Equal(time.Date(2026, 12, 26, 3, 10, 0, 0, time.UTC)) {
		t.Errorf("got %+v", s)
	}
	if got, want := f.last.URL.Query().Get("filter"), `heart_rate_variability.sample_time.physical_time >= "2026-12-25T10:00:00Z"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
}

// Steps go through reconcile, which merges overlapping sources (phone and
// wearable) instead of double-counting them.
func TestStepsSinceSumsReconciledPages(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/steps/dataPoints:reconcile?": `{"nextPageToken":"p2","dataPoints":[
			{"steps":{"interval":{"startTime":"2026-12-26T09:01:00Z","endTime":"2026-12-26T09:02:00Z"},"count":"40"}},
			{"steps":{"interval":{"startTime":"2026-12-26T09:00:00Z","endTime":"2026-12-26T09:01:00Z"},"count":"60"}}]}`,
		"/v4/users/me/dataTypes/steps/dataPoints:reconcile?p2": `{"dataPoints":[
			{"steps":{"interval":{"startTime":"2026-12-25T10:00:00Z","endTime":"2026-12-25T10:01:00Z"},"count":"1000"}}]}`,
	})

	total, err := c.StepsSince(context.Background(), since)
	if err != nil {
		t.Fatalf("StepsSince: %v", err)
	}
	if total != 1100 {
		t.Errorf("total = %v, want 1100", total)
	}
	if got, want := f.last.URL.Query().Get("filter"), `steps.interval.start_time >= "2026-12-25T10:00:00Z"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
}

func TestAPIErrorTruncatesNonJSONBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>" + strings.Repeat("x", 100000) + "</html>"))
	}))
	defer srv.Close()

	_, _, err := healthapi.New(srv.URL, srv.Client()).LatestHeartRate(context.Background(), since)
	if err == nil {
		t.Fatal("want error")
	}
	if !strings.Contains(err.Error(), "502") || len(err.Error()) > 1024 {
		t.Errorf("want a short error with the status, got %d bytes", len(err.Error()))
	}
}

func TestLatestHRVIgnoresPointWithoutRMSSD(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate-variability/dataPoints?": `{"dataPoints":[{
			"heartRateVariability":{"sampleTime":{"physicalTime":"2026-12-26T03:10:00Z"},
				"standardDeviationMilliseconds":51.3}}]}`,
	})

	s, ok, err := c.LatestHRV(context.Background(), since)
	if err != nil || ok {
		t.Errorf("SDNN-only point: want ok=false, got ok=%v sample=%+v err=%v", ok, s, err)
	}
}

// AIP-158 lets a page come back empty with a nextPageToken before the end of
// the results; the newest point is then on a later page.
func TestLatestHeartRateFollowsEmptyPages(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate/dataPoints?":   `{"nextPageToken":"p2"}`,
		"/v4/users/me/dataTypes/heart-rate/dataPoints?p2": `{"dataPoints":[],"nextPageToken":"p3"}`,
		"/v4/users/me/dataTypes/heart-rate/dataPoints?p3": `{"dataPoints":[{
			"heartRate":{"sampleTime":{"physicalTime":"2026-12-26T08:00:00Z"},"beatsPerMinute":"64"}}]}`,
	})

	s, ok, err := c.LatestHeartRate(context.Background(), since)
	if err != nil || !ok {
		t.Fatalf("LatestHeartRate: ok=%v err=%v", ok, err)
	}
	if s.Value != 64 {
		t.Errorf("Value = %v, want 64", s.Value)
	}
}

// An API that keeps handing out tokens for empty pages must not stall a poll.
func TestLatestHeartRateGivesUpOnEndlessEmptyPages(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate/dataPoints?":  `{"nextPageToken":"p"}`,
		"/v4/users/me/dataTypes/heart-rate/dataPoints?p": `{"nextPageToken":"p"}`,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) // fail fast, don't hang
	defer cancel()
	_, _, err := c.LatestHeartRate(ctx, since)
	if err == nil || !strings.Contains(err.Error(), "empty pages") {
		t.Errorf("want an error about endless empty pages, got %v", err)
	}
}
