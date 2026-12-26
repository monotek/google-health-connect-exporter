// Package collector polls Google Health readings in the background and
// exposes the last result as Prometheus metrics.
package collector

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
)

// Source is what the collector reads; *healthapi.Client implements it.
type Source interface {
	LatestHeartRate(ctx context.Context, since time.Time) (healthapi.Sample, bool, error)
	LatestRestingHeartRate(ctx context.Context, since time.Time) (healthapi.Sample, bool, error)
	LatestHRV(ctx context.Context, since time.Time) (healthapi.Sample, bool, error)
	StepsSince(ctx context.Context, since time.Time) (float64, error)
}

// pollTimeout bounds the API calls of one poll.
const pollTimeout = time.Minute

var (
	heartRateDesc = prometheus.NewDesc("google_health_heart_rate_bpm",
		"Most recent heart rate reading in the lookback window.", nil, nil)
	restingDesc = prometheus.NewDesc("google_health_resting_heart_rate_bpm",
		"Most recent daily resting heart rate in the lookback window.", nil, nil)
	hrvDesc = prometheus.NewDesc("google_health_hrv_rmssd_milliseconds",
		"Most recent heart rate variability reading (RMSSD) in the lookback window.", nil, nil)
	stepsDesc = prometheus.NewDesc("google_health_steps_today",
		"Steps since local midnight.", nil, nil)
	sampleTimeDesc = prometheus.NewDesc("google_health_last_sample_timestamp_seconds",
		"Unix time of the reading behind each value metric.", []string{"data_type"}, nil)
	successDesc = prometheus.NewDesc("google_health_query_success",
		"Whether the last poll of the data type succeeded (1) or failed (0).", []string{"data_type"}, nil)
	lastPollDesc = prometheus.NewDesc("google_health_last_poll_timestamp_seconds",
		"Unix time of the last API poll.", nil, nil)
)

// Collector queries the API on Poll and serves the last result on scrape,
// so the API load doesn't depend on how often Prometheus scrapes.
type Collector struct {
	src      Source
	lookback time.Duration
	now      func() time.Time

	mu       sync.Mutex
	snapshot []prometheus.Metric
}

// New returns a collector that reads readings from the last lookback, and
// steps since midnight in the location of now's result.
func New(src Source, lookback time.Duration, now func() time.Time) *Collector {
	return &Collector{src: src, lookback: lookback, now: now}
}

// Run polls at once and then every interval until ctx is done.
func (c *Collector) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		c.Poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Poll queries all data types in parallel and replaces the snapshot that
// scrapes return. Each data type reports its own success.
func (c *Collector) Poll(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, pollTimeout)
	defer cancel()

	now := c.now()
	since := now.Add(-c.lookback)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		metrics = []prometheus.Metric{
			prometheus.MustNewConstMetric(lastPollDesc, prometheus.GaugeValue, float64(now.Unix())),
		}
	)
	add := func(ms ...prometheus.Metric) {
		mu.Lock()
		defer mu.Unlock()
		metrics = append(metrics, ms...)
	}
	latest := func(dataType string, desc *prometheus.Desc, read func(context.Context, time.Time) (healthapi.Sample, bool, error)) {
		wg.Go(func() {
			s, ok, err := read(ctx, since)
			add(success(dataType, err))
			if ok {
				add(prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, s.Value),
					prometheus.MustNewConstMetric(sampleTimeDesc, prometheus.GaugeValue,
						float64(s.Time.UnixMilli())/1000, dataType))
			}
		})
	}
	latest("heart-rate", heartRateDesc, c.src.LatestHeartRate)
	latest("daily-resting-heart-rate", restingDesc, c.src.LatestRestingHeartRate)
	latest("heart-rate-variability", hrvDesc, c.src.LatestHRV)
	wg.Go(func() {
		steps, err := c.src.StepsSince(ctx, midnight)
		add(success("steps", err))
		if err == nil {
			add(prometheus.MustNewConstMetric(stepsDesc, prometheus.GaugeValue, steps))
		}
	})
	wg.Wait()

	c.mu.Lock()
	c.snapshot = metrics
	c.mu.Unlock()
}

func success(dataType string, err error) prometheus.Metric {
	v := 1.0
	if err != nil {
		v = 0
		slog.Warn("query failed", "data_type", dataType, "err", err)
	}
	return prometheus.MustNewConstMetric(successDesc, prometheus.GaugeValue, v, dataType)
}

// Describe implements prometheus.Collector.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{heartRateDesc, restingDesc, hrvDesc, stepsDesc, sampleTimeDesc, successDesc, lastPollDesc} {
		ch <- d
	}
}

// Collect implements prometheus.Collector: it sends the last poll's metrics
// and never calls the API.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	snapshot := c.snapshot
	c.mu.Unlock()
	for _, m := range snapshot {
		ch <- m
	}
}
