// Package collector polls Google Health readings in the background and
// exposes the last result as Prometheus metrics.
package collector

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
)

// Source is what the collector reads; *healthapi.Client implements it.
type Source interface {
	Newest(ctx context.Context, dt healthapi.DataType, since time.Time) (healthapi.DataPoint, bool, error)
	All(ctx context.Context, dt healthapi.DataType, since time.Time) ([]healthapi.DataPoint, error)
}

// pollTimeout bounds the API calls of one poll.
const pollTimeout = time.Minute

// maxParallel bounds the API calls in flight during a poll.
const maxParallel = 8

var (
	sampleTimeDesc = gauge("last_sample_timestamp_seconds",
		"Unix time of the reading behind each data type's metrics.", "data_type")
	successDesc = gauge("query_success",
		"Whether the last poll of the data type succeeded (1) or failed (0).", "data_type")
	lastPollDesc = gauge("last_poll_timestamp_seconds", "Unix time of the last API poll.")
)

// DataTypes returns every data type the collector can export, sorted.
func DataTypes() []healthapi.DataType { return slices.Sorted(maps.Keys(signals)) }

// Options configures a Collector.
type Options struct {
	// Lookback is how far back readings taken all the time (heart rate,
	// sleep, daily summaries) are read.
	Lookback time.Duration
	// SparseLookback is how far back readings taken now and then (weight,
	// workouts, ECG, notifications) are read.
	SparseLookback time.Duration
	// DataTypes are the data types to poll; empty means all of DataTypes().
	DataTypes []healthapi.DataType
	// Now returns the current time; its location sets local midnight.
	Now func() time.Time
}

// Collector queries the API on Poll and serves the last result on scrape,
// so the API load doesn't depend on how often Prometheus scrapes.
type Collector struct {
	src   Source
	opts  Options
	types []healthapi.DataType

	mu       sync.Mutex
	snapshot []prometheus.Metric
}

// New returns a collector for the configured data types.
func New(src Source, o Options) (*Collector, error) {
	var types []healthapi.DataType
	for _, dt := range o.DataTypes {
		if _, ok := signals[dt]; !ok {
			return nil, fmt.Errorf("unsupported data type %q", dt)
		}
		if !slices.Contains(types, dt) { // a type twice would export duplicate series
			types = append(types, dt)
		}
	}
	if len(types) == 0 {
		types = DataTypes()
	}
	return &Collector{src: src, opts: o, types: types}, nil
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

// Poll queries all data types and replaces the snapshot that scrapes
// return. Each data type reports its own success.
func (c *Collector) Poll(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, pollTimeout)
	defer cancel()

	now := c.opts.Now()
	since := map[window]time.Time{
		recent: now.Add(-c.opts.Lookback),
		sparse: now.Add(-c.opts.SparseLookback),
		today:  time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()),
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		sem     = make(chan struct{}, maxParallel)
		metrics = []prometheus.Metric{
			prometheus.MustNewConstMetric(lastPollDesc, prometheus.GaugeValue, float64(now.Unix())),
		}
	)
	for _, dt := range c.types {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			ms := c.read(ctx, dt, since[signals[dt].window])
			mu.Lock()
			metrics = append(metrics, ms...)
			mu.Unlock()
		})
	}
	wg.Wait()

	c.mu.Lock()
	c.snapshot = metrics
	c.mu.Unlock()
}

// read queries one data type and returns its metrics, including its
// query_success. A data point its signal can't handle fails the data type
// instead of crashing the exporter.
func (c *Collector) read(ctx context.Context, dt healthapi.DataType, from time.Time) (ms []prometheus.Metric) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("data point not understood", "data_type", dt, "panic", r)
			ms = []prometheus.Metric{prometheus.MustNewConstMetric(successDesc, prometheus.GaugeValue, 0, string(dt))}
		}
	}()
	sig := signals[dt]
	var (
		values  []value
		sampled time.Time
		err     error
	)
	if sig.newest != nil {
		var p healthapi.DataPoint
		var ok bool
		if p, ok, err = c.src.Newest(ctx, dt, from); err == nil && ok {
			if values = sig.newest(p); len(values) > 0 {
				sampled = p.Time
			}
		}
	} else {
		since := from
		if sig.spans {
			since = from.Add(-24 * time.Hour)
		}
		var pts []healthapi.DataPoint
		if pts, err = c.src.All(ctx, dt, since); err == nil {
			values = sig.all(pts, from)
			if sig.stamp {
				for _, p := range pts {
					if p.Time.After(sampled) {
						sampled = p.Time
					}
				}
			}
		}
	}

	ok := 1.0
	if err != nil {
		ok = 0
		slog.Warn("query failed", "data_type", dt, "err", err)
	}
	ms = []prometheus.Metric{prometheus.MustNewConstMetric(successDesc, prometheus.GaugeValue, ok, string(dt))}
	seen := map[string]bool{}
	for _, v := range values {
		// The API may repeat an entry (e.g. a heart rate zone); a series
		// exported twice would fail the whole scrape, so keep the first.
		key := v.desc.String() + "\xff" + strings.Join(v.labels, "\xff")
		if seen[key] {
			continue
		}
		seen[key] = true
		ms = append(ms, prometheus.MustNewConstMetric(v.desc, prometheus.GaugeValue, v.v, v.labels...))
	}
	if !sampled.IsZero() {
		ms = append(ms, prometheus.MustNewConstMetric(sampleTimeDesc, prometheus.GaugeValue,
			float64(sampled.UnixMilli())/1000, string(dt)))
	}
	return ms
}

// Describe implements prometheus.Collector.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range descs {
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
