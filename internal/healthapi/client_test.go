package healthapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
)

var (
	berlin = time.FixedZone("CET", 3600)
	// since is 25.12.2026 11:00 local time (10:00 UTC).
	since = time.Date(2026, 12, 25, 11, 0, 0, 0, berlin)
)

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

func (f *fakeAPI) filter() string { return f.last.URL.Query().Get("filter") }

func TestNewestReadsSampleInWindow(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate/dataPoints?": `{"dataPoints":[{
			"name":"users/me/dataTypes/heart-rate/dataPoints/hr-1",
			"dataSource":{"recordingMethod":"ACTIVELY_MEASURED"},
			"heartRate":{"sampleTime":{"physicalTime":"2026-12-26T08:00:00Z","utcOffset":"0s"},
				"beatsPerMinute":"72","metadata":{"sensorLocation":"WRIST"}}}]}`,
	})

	p, ok, err := c.Newest(context.Background(), "heart-rate", since)
	if err != nil || !ok {
		t.Fatalf("Newest: ok=%v err=%v", ok, err)
	}
	if p.HeartRate == nil || p.HeartRate.BeatsPerMinute != 72 {
		t.Errorf("HeartRate = %+v, want 72 bpm", p.HeartRate)
	}
	if !p.Time.Equal(time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("Time = %v", p.Time)
	}
	if got, want := f.filter(), `heart_rate.sample_time.physical_time >= "2026-12-25T10:00:00Z"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
	if q := f.last.URL.Query().Get("pageSize"); q != "1" {
		t.Errorf("pageSize = %q, want 1 (API returns newest first)", q)
	}
}

func TestNewestDecodesNumberFieldsOfOtherSampleTypes(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/oxygen-saturation/dataPoints?": `{"dataPoints":[{
			"oxygenSaturation":{"sampleTime":{"physicalTime":"2026-12-26T03:00:00Z"},"percentage":96.5}}]}`,
	})

	p, ok, err := c.Newest(context.Background(), "oxygen-saturation", since)
	if err != nil || !ok {
		t.Fatalf("Newest: ok=%v err=%v", ok, err)
	}
	if p.OxygenSaturation == nil || p.OxygenSaturation.Percentage != 96.5 {
		t.Errorf("OxygenSaturation = %+v, want 96.5", p.OxygenSaturation)
	}
	if got, want := f.filter(), `oxygen_saturation.sample_time.physical_time >= "2026-12-25T10:00:00Z"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
}

func TestNewestReportsNoDataInWindow(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate/dataPoints?": `{}`,
	})
	_, ok, err := c.Newest(context.Background(), "heart-rate", since)
	if err != nil || ok {
		t.Errorf("want ok=false and no error, got ok=%v err=%v", ok, err)
	}
}

// A daily point's time is midnight of its date in since's location.
func TestNewestDailyUsesDateFilterAndLocalMidnight(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/daily-resting-heart-rate/dataPoints?": `{"dataPoints":[{
			"dailyRestingHeartRate":{"date":{"year":2026,"month":12,"day":26},
				"dailyRestingHeartRateMetadata":{"calculationMethod":"WITH_SLEEP"},"beatsPerMinute":"58"}}]}`,
	})

	p, ok, err := c.Newest(context.Background(), "daily-resting-heart-rate", since)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if p.DailyRestingHeartRate.BeatsPerMinute != 58 {
		t.Errorf("bpm = %v, want 58", p.DailyRestingHeartRate.BeatsPerMinute)
	}
	if want := time.Date(2026, 12, 26, 0, 0, 0, 0, berlin); !p.Time.Equal(want) {
		t.Errorf("Time = %v, want %v", p.Time, want)
	}
	if got, want := f.filter(), `daily_resting_heart_rate.date >= "2026-12-25"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
}

// Session types filter on the civil (local) start time; the point's time is
// the end of its interval.
func TestNewestSessionUsesCivilStartTimeFilter(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/exercise/dataPoints?": `{"dataPoints":[{"exercise":{
			"interval":{"startTime":"2026-12-26T07:00:00Z","endTime":"2026-12-26T07:45:00Z"},
			"exerciseType":"RUNNING","displayName":"Run","activeDuration":"2400s",
			"metricsSummary":{"caloriesKcal":410.5,"distanceMillimeters":7200000,"steps":"6900",
				"averageHeartRateBeatsPerMinute":"151"}}}]}`,
	})

	p, ok, err := c.Newest(context.Background(), "exercise", since)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	e := p.Exercise
	if e == nil || e.ExerciseType != "RUNNING" || e.ActiveDuration != "2400s" ||
		*e.MetricsSummary.Steps != 6900 || *e.MetricsSummary.CaloriesKcal != 410.5 {
		t.Errorf("Exercise = %+v", e)
	}
	if want := time.Date(2026, 12, 26, 7, 45, 0, 0, time.UTC); !p.Time.Equal(want) {
		t.Errorf("Time = %v, want the interval end %v", p.Time, want)
	}
	if got, want := f.filter(), `exercise.interval.civil_start_time >= "2026-12-25T11:00:00"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
}

func TestNewestSleepFiltersOnEndTime(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/sleep/dataPoints?": `{"dataPoints":[{"sleep":{
			"interval":{"startTime":"2026-12-25T22:10:00Z","endTime":"2026-12-26T05:40:00Z"},
			"type":"STAGES",
			"summary":{"minutesAsleep":"402","minutesAwake":"48","minutesInSleepPeriod":"450",
				"minutesToFallAsleep":"12","stagesSummary":[{"type":"DEEP","minutes":"71","count":"4"}]}}}]}`,
	})

	p, ok, err := c.Newest(context.Background(), "sleep", since)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if s := p.Sleep.Summary; s.MinutesAsleep != 402 || len(s.StagesSummary) != 1 || s.StagesSummary[0].Minutes != 71 {
		t.Errorf("Sleep summary = %+v", s)
	}
	if got, want := f.filter(), `sleep.interval.end_time >= "2026-12-25T10:00:00Z"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
}

func TestNewestCallsV4BetaForBetaTypes(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4beta/users/me/dataTypes/speed/dataPoints?": `{"dataPoints":[{
			"speed":{"sampleTime":{"physicalTime":"2026-12-26T07:10:00Z"},"millimetersPerSecond":"3100"}}]}`,
	})

	p, ok, err := c.Newest(context.Background(), "speed", since)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if p.Speed.MillimetersPerSecond != 3100 {
		t.Errorf("Speed = %+v", p.Speed)
	}
}

func TestNewestRejectsUnknownDataType(t *testing.T) {
	_, c := newFakeAPI(t, nil)
	if _, _, err := c.Newest(context.Background(), "blood-pressure", since); err == nil {
		t.Error("want error for a data type the client doesn't know")
	}
}

func TestAPIErrorIncludesStatusAndMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":403,"message":"Request is missing required scope.","status":"PERMISSION_DENIED"}}`))
	}))
	defer srv.Close()

	_, _, err := healthapi.New(srv.URL, srv.Client()).Newest(context.Background(), "heart-rate", since)
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"heart-rate", "403", "missing required scope"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestAPIErrorTruncatesNonJSONBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>" + strings.Repeat("x", 100000) + "</html>"))
	}))
	defer srv.Close()

	_, _, err := healthapi.New(srv.URL, srv.Client()).Newest(context.Background(), "heart-rate", since)
	if err == nil {
		t.Fatal("want error")
	}
	if !strings.Contains(err.Error(), "502") || len(err.Error()) > 1024 {
		t.Errorf("want a short error with the status, got %d bytes", len(err.Error()))
	}
}

// AIP-158 lets a page come back empty with a nextPageToken before the end of
// the results; the newest point is then on a later page.
func TestNewestFollowsEmptyPages(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate/dataPoints?":   `{"nextPageToken":"p2"}`,
		"/v4/users/me/dataTypes/heart-rate/dataPoints?p2": `{"dataPoints":[],"nextPageToken":"p3"}`,
		"/v4/users/me/dataTypes/heart-rate/dataPoints?p3": `{"dataPoints":[{
			"heartRate":{"sampleTime":{"physicalTime":"2026-12-26T08:00:00Z"},"beatsPerMinute":"64"}}]}`,
	})

	p, ok, err := c.Newest(context.Background(), "heart-rate", since)
	if err != nil || !ok {
		t.Fatalf("Newest: ok=%v err=%v", ok, err)
	}
	if p.HeartRate.BeatsPerMinute != 64 {
		t.Errorf("bpm = %v, want 64", p.HeartRate.BeatsPerMinute)
	}
}

// An API that keeps handing out tokens for empty pages must not stall a poll.
func TestNewestGivesUpOnEndlessEmptyPages(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/heart-rate/dataPoints?":  `{"nextPageToken":"p"}`,
		"/v4/users/me/dataTypes/heart-rate/dataPoints?p": `{"nextPageToken":"p"}`,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) // fail fast, don't hang
	defer cancel()
	_, _, err := c.Newest(ctx, "heart-rate", since)
	if err == nil || !strings.Contains(err.Error(), "empty pages") {
		t.Errorf("want an error about endless empty pages, got %v", err)
	}
}

// Types that support reconcile are read through it, which merges overlapping
// sources (phone and wearable) instead of returning both.
func TestAllReadsReconciledPages(t *testing.T) {
	f, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/steps/dataPoints:reconcile?": `{"nextPageToken":"p2","dataPoints":[
			{"steps":{"interval":{"startTime":"2026-12-26T09:01:00Z","endTime":"2026-12-26T09:02:00Z"},"count":"40"}},
			{"steps":{"interval":{"startTime":"2026-12-26T09:00:00Z","endTime":"2026-12-26T09:01:00Z"},"count":"60"}}]}`,
		"/v4/users/me/dataTypes/steps/dataPoints:reconcile?p2": `{"dataPoints":[
			{"steps":{"interval":{"startTime":"2026-12-25T10:00:00Z","endTime":"2026-12-25T10:01:00Z"},"count":"1000"}}]}`,
	})

	pts, err := c.All(context.Background(), "steps", since)
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	var counts []int64
	for _, p := range pts {
		counts = append(counts, int64(p.Steps.Count))
	}
	if !slices.Equal(counts, []int64{40, 60, 1000}) {
		t.Errorf("counts = %v, want [40 60 1000]", counts)
	}
	if got, want := f.filter(), `steps.interval.start_time >= "2026-12-25T10:00:00Z"`; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
	if q := f.last.URL.Query().Get("pageSize"); q != "10000" {
		t.Errorf("pageSize = %q, want 10000", q)
	}
}

func TestAllSkipsPointsWithoutTheDataTypesMember(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/steps/dataPoints:reconcile?": `{"dataPoints":[
			{"steps":{"count":"40"}},{"dataPointName":"something-else"}]}`,
	})
	pts, err := c.All(context.Background(), "steps", since)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 1 || pts[0].Steps == nil {
		t.Errorf("want only the steps point, got %+v", pts)
	}
}

// Types without reconcile are read with list.
func TestAllListsTypesWithoutReconcile(t *testing.T) {
	_, c := newFakeAPI(t, map[string]string{
		"/v4/users/me/dataTypes/irregular-rhythm-notification/dataPoints?": `{"dataPoints":[
			{"irregularRhythmNotification":{"interval":{"startTime":"2026-12-26T02:00:00Z","endTime":"2026-12-26T02:30:00Z"}}},
			{"irregularRhythmNotification":{"interval":{"startTime":"2026-12-25T23:00:00Z","endTime":"2026-12-25T23:30:00Z"}}}]}`,
	})

	pts, err := c.All(context.Background(), "irregular-rhythm-notification", since)
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(pts) != 2 || pts[0].IrregularRhythmNotification == nil {
		t.Errorf("got %d points: %+v", len(pts), pts)
	}
}

func TestScopesCoverTheDataTypesOnce(t *testing.T) {
	got, err := healthapi.Scopes([]healthapi.DataType{"heart-rate", "weight", "steps", "sleep"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"https://www.googleapis.com/auth/googlehealth.activity_and_fitness.readonly",
		"https://www.googleapis.com/auth/googlehealth.health_metrics_and_measurements.readonly",
		"https://www.googleapis.com/auth/googlehealth.sleep.readonly",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Scopes = %v, want %v", got, want)
	}
	mind, _ := healthapi.Scopes([]healthapi.DataType{"mindfulness-session"})
	if !slices.Contains(mind, "https://www.googleapis.com/auth/googlehealth.health_metrics_and_measurements.readonly") {
		t.Errorf("mindfulness-session scopes = %v, want the health metrics scope for its heart rate too", mind)
	}
	if _, err := healthapi.Scopes([]healthapi.DataType{"blood-pressure"}); err == nil {
		t.Error("want error for an unknown data type")
	}
}
