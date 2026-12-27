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

// Client calls the Google Health API with an authorized HTTP client.
type Client struct {
	baseURL string
	hc      *http.Client
}

// New returns a client for the API at baseURL (https://health.googleapis.com).
// hc must add the OAuth bearer token, e.g. an oauth2.Config.Client.
func New(baseURL string, hc *http.Client) *Client { return &Client{baseURL: baseURL, hc: hc} }

// maxEmptyPages bounds how many empty pages Newest follows before it gives
// up, so an API that keeps handing out page tokens can't stall a poll.
const maxEmptyPages = 10

// allPageSize is the largest page list and reconcile accept.
const allPageSize = 10000

// Newest returns the newest data point of dt recorded at or after since.
// Daily points count from since's day, and their Time is midnight in
// since's location.
//
// It reads one-element pages: list orders data points by start time, newest
// first ("Data points in the response will be ordered by the interval start
// time in descending order", see
// https://developers.google.com/health/reference/rest/v4/users.dataTypes.dataPoints/list).
// A page may be empty before the end of the results (AIP-158), so it follows
// nextPageToken until a page holds a point or the results end.
func (c *Client) Newest(ctx context.Context, dt DataType, since time.Time) (DataPoint, bool, error) {
	q, err := newQuery(dt, since, false)
	if err != nil {
		return DataPoint{}, false, err
	}
	token := ""
	for range maxEmptyPages {
		p, err := c.fetchPage(ctx, q, 1, token)
		switch {
		case err != nil:
			return DataPoint{}, false, err
		case len(p.points) > 0:
			return p.points[0], true, nil
		case p.next == "":
			return DataPoint{}, false, nil
		}
		token = p.next
	}
	return DataPoint{}, false, fmt.Errorf("%s/dataPoints: no data point after %d empty pages", dt, maxEmptyPages)
}

// All returns every data point of dt recorded at or after since. Types that
// support reconcile are read through it: it merges overlapping sources
// (e.g. phone and wearable) into one stream instead of returning both, so
// sums don't count anything twice.
func (c *Client) All(ctx context.Context, dt DataType, since time.Time) ([]DataPoint, error) {
	q, err := newQuery(dt, since, true)
	if err != nil {
		return nil, err
	}
	var all []DataPoint
	token := ""
	for {
		p, err := c.fetchPage(ctx, q, allPageSize, token)
		if err != nil {
			return nil, err
		}
		all = append(all, p.points...)
		if p.next == "" {
			return all, nil
		}
		token = p.next
	}
}

type query struct {
	dt      DataType
	version string // "v4" or "v4beta"
	method  string // "dataPoints" (list) or "dataPoints:reconcile"
	filter  string
	loc     *time.Location // for the time of daily points
}

// newQuery builds the query for points of dt at or after since, through
// reconcile when preferred and the type supports it.
func newQuery(dt DataType, since time.Time, preferReconcile bool) (query, error) {
	s, err := lookup(dt)
	if err != nil {
		return query{}, err
	}
	q := query{dt: dt, version: "v4", method: "dataPoints", filter: filter(dt, s.kind, since), loc: since.Location()}
	if s.beta {
		q.version = "v4beta"
	}
	if preferReconcile && s.reconcile {
		q.method = "dataPoints:reconcile"
	}
	return q, nil
}

// filter returns the AIP-160 list filter for points of dt at or after since.
func filter(dt DataType, k kind, since time.Time) string {
	f := dt.filterField()
	switch k {
	case daily:
		return fmt.Sprintf("%s.date >= %q", f, since.Format(time.DateOnly))
	case interval:
		return fmt.Sprintf("%s.interval.start_time >= %q", f, since.UTC().Format(time.RFC3339))
	case civilSession:
		return fmt.Sprintf("%s.interval.civil_start_time >= %q", f, since.Format("2006-01-02T15:04:05"))
	case endTimeSession:
		return fmt.Sprintf("%s.interval.end_time >= %q", f, since.UTC().Format(time.RFC3339))
	default:
		return fmt.Sprintf("%s.sample_time.physical_time >= %q", f, since.UTC().Format(time.RFC3339))
	}
}

type page struct {
	points []DataPoint
	next   string
}

// fetchPage calls q's method for one page.
func (c *Client) fetchPage(ctx context.Context, q query, pageSize int, pageToken string) (page, error) {
	v := url.Values{"filter": {q.filter}, "pageSize": {strconv.Itoa(pageSize)}}
	if pageToken != "" {
		v.Set("pageToken", pageToken)
	}
	u := c.baseURL + "/" + q.version + "/users/me/dataTypes/" + string(q.dt) + "/" + q.method + "?" + v.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return page{}, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return page{}, fmt.Errorf("%s/%s: %w", q.dt, q.method, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return page{}, fmt.Errorf("%s/%s: read body: %w", q.dt, q.method, err)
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
		return page{}, fmt.Errorf("%s/%s: HTTP %d: %s", q.dt, q.method, resp.StatusCode, msg)
	}
	var raw struct {
		DataPoints    []json.RawMessage `json:"dataPoints"`
		NextPageToken string            `json:"nextPageToken"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return page{}, fmt.Errorf("%s/%s: decode response: %w", q.dt, q.method, err)
	}
	p := page{next: raw.NextPageToken, points: make([]DataPoint, 0, len(raw.DataPoints))}
	for _, r := range raw.DataPoints {
		dp, ok, err := decodePoint(r, q.dt, q.loc)
		if err != nil {
			return page{}, fmt.Errorf("%s/%s: decode data point: %w", q.dt, q.method, err)
		}
		if ok {
			p.points = append(p.points, dp)
		}
	}
	return p, nil
}

// decodePoint decodes a data point and sets its Time from the time fields of
// its dt member. A point without that member is dropped (ok false), so
// callers can rely on it being set.
func decodePoint(r json.RawMessage, dt DataType, loc *time.Location) (_ DataPoint, ok bool, _ error) {
	var dp DataPoint
	if err := json.Unmarshal(r, &dp); err != nil {
		return DataPoint{}, false, err
	}
	if !dp.has(dt.unionField()) {
		return DataPoint{}, false, nil
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(r, &members); err != nil {
		return DataPoint{}, false, err
	}
	var t Timing
	if err := json.Unmarshal(members[dt.unionField()], &t); err != nil {
		return DataPoint{}, false, err
	}
	dp.Time = t.at(loc)
	return dp, true, nil
}
