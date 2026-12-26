package collector_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/monotek/google-health-connect-exporter/internal/collector"
	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
)

var berlin = time.FixedZone("CET", 3600)

// now is 26.12.2026 14:30 local time.
var now = time.Date(2026, 12, 26, 14, 30, 0, 0, berlin)

type reading struct {
	s   healthapi.Sample
	ok  bool
	err error
}

type fakeSource struct {
	hr, resting, hrv reading
	steps            float64
	stepsErr         error
	stepsSince       time.Time
	hrSince          time.Time
	hrCalls          int
}

func (f *fakeSource) LatestHeartRate(_ context.Context, since time.Time) (healthapi.Sample, bool, error) {
	f.hrSince = since
	f.hrCalls++
	return f.hr.s, f.hr.ok, f.hr.err
}

func (f *fakeSource) LatestRestingHeartRate(context.Context, time.Time) (healthapi.Sample, bool, error) {
	return f.resting.s, f.resting.ok, f.resting.err
}

func (f *fakeSource) LatestHRV(context.Context, time.Time) (healthapi.Sample, bool, error) {
	return f.hrv.s, f.hrv.ok, f.hrv.err
}

func (f *fakeSource) StepsSince(_ context.Context, since time.Time) (float64, error) {
	f.stepsSince = since
	return f.steps, f.stepsErr
}

// polled returns a collector that has polled src once.
func polled(src collector.Source) *collector.Collector {
	c := collector.New(src, 24*time.Hour, func() time.Time { return now })
	c.Poll(context.Background())
	return c
}

func TestCollectorExposesLatestReadings(t *testing.T) {
	src := &fakeSource{
		hr:      reading{s: healthapi.Sample{Time: time.Unix(1798270000, 0), Value: 72}, ok: true},
		resting: reading{s: healthapi.Sample{Time: time.Unix(1798239600, 0), Value: 58}, ok: true},
		hrv:     reading{s: healthapi.Sample{Time: time.Unix(1798250000, 0), Value: 44.2}, ok: true},
		steps:   4321,
	}

	want := `
# HELP google_health_heart_rate_bpm Most recent heart rate reading in the lookback window.
# TYPE google_health_heart_rate_bpm gauge
google_health_heart_rate_bpm 72
# HELP google_health_hrv_rmssd_milliseconds Most recent heart rate variability reading (RMSSD) in the lookback window.
# TYPE google_health_hrv_rmssd_milliseconds gauge
google_health_hrv_rmssd_milliseconds 44.2
# HELP google_health_last_sample_timestamp_seconds Unix time of the reading behind each value metric.
# TYPE google_health_last_sample_timestamp_seconds gauge
google_health_last_sample_timestamp_seconds{data_type="daily-resting-heart-rate"} 1.7982396e+09
google_health_last_sample_timestamp_seconds{data_type="heart-rate"} 1.79827e+09
google_health_last_sample_timestamp_seconds{data_type="heart-rate-variability"} 1.79825e+09
# HELP google_health_last_poll_timestamp_seconds Unix time of the last API poll.
# TYPE google_health_last_poll_timestamp_seconds gauge
google_health_last_poll_timestamp_seconds 1.7982918e+09
# HELP google_health_resting_heart_rate_bpm Most recent daily resting heart rate in the lookback window.
# TYPE google_health_resting_heart_rate_bpm gauge
google_health_resting_heart_rate_bpm 58
# HELP google_health_query_success Whether the last poll of the data type succeeded (1) or failed (0).
# TYPE google_health_query_success gauge
google_health_query_success{data_type="daily-resting-heart-rate"} 1
google_health_query_success{data_type="heart-rate"} 1
google_health_query_success{data_type="heart-rate-variability"} 1
google_health_query_success{data_type="steps"} 1
# HELP google_health_steps_today Steps since local midnight.
# TYPE google_health_steps_today gauge
google_health_steps_today 4321
`
	if err := testutil.CollectAndCompare(polled(src), strings.NewReader(want)); err != nil {
		t.Error(err)
	}
}

func TestCollectorQueriesLookbackWindowAndLocalMidnight(t *testing.T) {
	src := &fakeSource{}
	polled(src)

	if want := now.Add(-24 * time.Hour); !src.hrSince.Equal(want) {
		t.Errorf("heart rate since = %v, want %v", src.hrSince, want)
	}
	if want := time.Date(2026, 12, 26, 0, 0, 0, 0, berlin); !src.stepsSince.Equal(want) {
		t.Errorf("steps since = %v, want local midnight %v", src.stepsSince, want)
	}
}

func TestCollectorReportsFailedDataTypeAndKeepsOthers(t *testing.T) {
	src := &fakeSource{
		hr:       reading{s: healthapi.Sample{Time: time.Unix(1798270000, 0), Value: 72}, ok: true},
		resting:  reading{err: errors.New("HTTP 403")},
		stepsErr: errors.New("HTTP 429"),
	}

	want := `
# HELP google_health_heart_rate_bpm Most recent heart rate reading in the lookback window.
# TYPE google_health_heart_rate_bpm gauge
google_health_heart_rate_bpm 72
# HELP google_health_query_success Whether the last poll of the data type succeeded (1) or failed (0).
# TYPE google_health_query_success gauge
google_health_query_success{data_type="daily-resting-heart-rate"} 0
google_health_query_success{data_type="heart-rate"} 1
google_health_query_success{data_type="heart-rate-variability"} 1
google_health_query_success{data_type="steps"} 0
`
	err := testutil.CollectAndCompare(polled(src), strings.NewReader(want),
		"google_health_heart_rate_bpm", "google_health_query_success",
		"google_health_resting_heart_rate_bpm", "google_health_steps_today")
	if err != nil {
		t.Error(err)
	}
}

func TestScrapeServesLastPollWithoutQueryingAPI(t *testing.T) {
	src := &fakeSource{hr: reading{s: healthapi.Sample{Time: time.Unix(1798270000, 0), Value: 72}, ok: true}}
	c := polled(src)

	testutil.CollectAndCount(c)
	testutil.CollectAndCount(c)
	if src.hrCalls != 1 {
		t.Errorf("API queried %d times for one poll and two scrapes, want 1", src.hrCalls)
	}
	if got := testutil.CollectAndCount(c, "google_health_heart_rate_bpm"); got != 1 {
		t.Errorf("scrape exposes %d heart rate metrics, want 1", got)
	}
}

func TestScrapeBeforeFirstPollExposesNothing(t *testing.T) {
	src := &fakeSource{hr: reading{s: healthapi.Sample{Value: 72}, ok: true}}
	c := collector.New(src, 24*time.Hour, func() time.Time { return now })

	if got := testutil.CollectAndCount(c); got != 0 {
		t.Errorf("got %d metrics before the first poll, want 0", got)
	}
	if src.hrCalls != 0 {
		t.Error("scrape queried the API")
	}
}

func TestRunPollsImmediatelyAndStopsWithContext(t *testing.T) {
	src := &fakeSource{hr: reading{s: healthapi.Sample{Value: 72}, ok: true}}
	c := collector.New(src, 24*time.Hour, func() time.Time { return now })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx, time.Hour); close(done) }()

	deadline := time.Now().Add(2 * time.Second)
	for testutil.CollectAndCount(c, "google_health_heart_rate_bpm") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("Run did not poll at start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}
