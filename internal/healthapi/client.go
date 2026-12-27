// Package healthapi reads data points from the Google Health API v4.
//
// API reference: https://developers.google.com/health/reference/rest
package healthapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Sample is one reading: its value and when it was taken.
type Sample struct {
	Time  time.Time
	Value float64
}

// Client calls the Google Health API with an authorized HTTP client.
type Client struct {
	baseURL string
	hc      *http.Client
}

// New returns a client for the API at baseURL (https://health.googleapis.com).
// hc must add the OAuth bearer token, e.g. an oauth2.Config.Client.
func New(baseURL string, hc *http.Client) *Client { return &Client{baseURL: baseURL, hc: hc} }

// The API serializes int64 fields as JSON strings; the ",string" tags parse them.
type dataPoint struct {
	HeartRate *struct {
		SampleTime sampleTime `json:"sampleTime"`
		BPM        int64      `json:"beatsPerMinute,string"`
	} `json:"heartRate"`
	DailyRestingHeartRate *struct {
		Date civilDate `json:"date"`
		BPM  int64     `json:"beatsPerMinute,string"`
	} `json:"dailyRestingHeartRate"`
	HeartRateVariability *struct {
		SampleTime sampleTime `json:"sampleTime"`
		RMSSD      *float64   `json:"rootMeanSquareOfSuccessiveDifferencesMilliseconds"` // absent on SDNN-only points
	} `json:"heartRateVariability"`
	Steps *struct {
		Count int64 `json:"count,string"`
	} `json:"steps"`
}

type sampleTime struct {
	PhysicalTime time.Time `json:"physicalTime"`
}

type civilDate struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

type listResponse struct {
	DataPoints    []dataPoint `json:"dataPoints"`
	NextPageToken string      `json:"nextPageToken"`
}

// LatestHeartRate returns the newest heart-rate reading taken at or after since.
// ok is false when there is none.
func (c *Client) LatestHeartRate(ctx context.Context, since time.Time) (s Sample, ok bool, err error) {
	p, ok, err := c.newest(ctx, "heart-rate", physicalSince("heart_rate.sample_time.physical_time", since))
	if !ok || err != nil || p.HeartRate == nil {
		return Sample{}, false, err
	}
	return Sample{Time: p.HeartRate.SampleTime.PhysicalTime, Value: float64(p.HeartRate.BPM)}, true, nil
}

// LatestRestingHeartRate returns the newest daily resting heart rate for the
// day of since or later. Its Time is midnight of that day in since's location.
func (c *Client) LatestRestingHeartRate(ctx context.Context, since time.Time) (Sample, bool, error) {
	filter := fmt.Sprintf("daily_resting_heart_rate.date >= %q", since.Format(time.DateOnly))
	p, ok, err := c.newest(ctx, "daily-resting-heart-rate", filter)
	if !ok || err != nil || p.DailyRestingHeartRate == nil {
		return Sample{}, false, err
	}
	d := p.DailyRestingHeartRate.Date
	day := time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, since.Location())
	return Sample{Time: day, Value: float64(p.DailyRestingHeartRate.BPM)}, true, nil
}

// LatestHRV returns the newest heart rate variability reading (RMSSD in
// milliseconds) taken at or after since.
func (c *Client) LatestHRV(ctx context.Context, since time.Time) (Sample, bool, error) {
	p, ok, err := c.newest(ctx, "heart-rate-variability",
		physicalSince("heart_rate_variability.sample_time.physical_time", since))
	if !ok || err != nil || p.HeartRateVariability == nil || p.HeartRateVariability.RMSSD == nil {
		return Sample{}, false, err
	}
	return Sample{Time: p.HeartRateVariability.SampleTime.PhysicalTime, Value: *p.HeartRateVariability.RMSSD}, true, nil
}

// StepsSince returns the number of steps in intervals starting at or after
// since. It reads the reconciled stream, which merges overlapping sources
// (e.g. phone and wearable) instead of counting their steps twice; see
// https://developers.google.com/health/data-types/steps
func (c *Client) StepsSince(ctx context.Context, since time.Time) (float64, error) {
	filter := physicalSince("steps.interval.start_time", since)
	var total int64
	token := ""
	for {
		page, err := c.fetchPage(ctx, "steps", "dataPoints:reconcile", filter, 10000, token)
		if err != nil {
			return 0, err
		}
		for _, p := range page.DataPoints {
			if p.Steps != nil {
				total += p.Steps.Count
			}
		}
		if page.NextPageToken == "" {
			return float64(total), nil
		}
		token = page.NextPageToken
	}
}

func physicalSince(field string, since time.Time) string {
	return fmt.Sprintf("%s >= %q", field, since.UTC().Format(time.RFC3339))
}

// maxEmptyPages bounds how many empty pages newest follows before it gives
// up, so an API that keeps handing out page tokens can't stall a poll.
const maxEmptyPages = 10

// newest returns the first data point of one-element pages: the API orders
// data points by start time, newest first ("Data points in the response will
// be ordered by the interval start time in descending order", see
// https://developers.google.com/health/reference/rest/v4/users.dataTypes.dataPoints/list).
// A page may be empty before the end of the results (AIP-158), so it follows
// nextPageToken until a page holds a point or the results end.
func (c *Client) newest(ctx context.Context, dataType, filter string) (dataPoint, bool, error) {
	token := ""
	for range maxEmptyPages {
		page, err := c.fetchPage(ctx, dataType, "dataPoints", filter, 1, token)
		switch {
		case err != nil:
			return dataPoint{}, false, err
		case len(page.DataPoints) > 0:
			return page.DataPoints[0], true, nil
		case page.NextPageToken == "":
			return dataPoint{}, false, nil
		}
		token = page.NextPageToken
	}
	return dataPoint{}, false, fmt.Errorf("%s/dataPoints: no data point after %d empty pages", dataType, maxEmptyPages)
}

// fetchPage calls method ("dataPoints" for list, "dataPoints:reconcile") for one page.
func (c *Client) fetchPage(ctx context.Context, dataType, method, filter string, pageSize int, pageToken string) (listResponse, error) {
	q := url.Values{"filter": {filter}, "pageSize": {strconv.Itoa(pageSize)}}
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	u := c.baseURL + "/v4/users/me/dataTypes/" + dataType + "/" + method + "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return listResponse{}, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return listResponse{}, fmt.Errorf("%s/%s: %w", dataType, method, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return listResponse{}, fmt.Errorf("%s/%s: read body: %w", dataType, method, err)
	}
	if resp.StatusCode != http.StatusOK {
		var apiErr struct {
			Error struct {
				Message string `json:"message"`
				Status  string `json:"status"`
			} `json:"error"`
		}
		var msg string
		if json.Unmarshal(body, &apiErr) == nil && apiErr.Error.Message != "" {
			msg = apiErr.Error.Status + ": " + apiErr.Error.Message
		} else {
			msg = string(body[:min(len(body), 256)])
		}
		return listResponse{}, fmt.Errorf("%s/%s: HTTP %d: %s", dataType, method, resp.StatusCode, msg)
	}
	var page listResponse
	if err := json.Unmarshal(body, &page); err != nil {
		return listResponse{}, fmt.Errorf("%s/%s: decode response: %w", dataType, method, err)
	}
	return page, nil
}
