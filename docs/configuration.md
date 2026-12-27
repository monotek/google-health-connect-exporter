# Configuration and metrics

## How it polls

The exporter queries the Google Health API in the background every `POLL_INTERVAL` and keeps the
last result in memory. Prometheus scrapes are served from that result and never call Google. So the
API load stays the same however often, and from however many Prometheus servers, it is scraped.

One poll costs four API calls, plus one per extra page of steps (rarely more than one).
Google allows 300 requests per user per minute, so even `POLL_INTERVAL=1m` is far below the limit.
New data only arrives when the phone syncs, so the default of five minutes loses little.

## Environment variables

| Variable | Default | Description |
| --- | --- | --- |
| `GOOGLE_CLIENT_ID` | *required* | OAuth client ID ([setup](google-cloud-setup.md)) |
| `GOOGLE_CLIENT_SECRET` | *required* | OAuth client secret |
| `GOOGLE_REFRESH_TOKEN` | – | Refresh token. When unset, the exporter reads `GOOGLE_TOKEN_FILE`. |
| `GOOGLE_TOKEN_FILE` | `token.json` (`/data/token.json` in the image) | Token file written by `login` and read by `serve` |
| `POLL_INTERVAL` | `5m` | How often to query the API (Go duration) |
| `LOOKBACK` | `24h` | How far back to look for the latest heart rate, resting heart rate and HRV (Go duration) |
| `LISTEN_ADDRESS` | `:8080` | Address of the HTTP server |
| `TZ` | system | Time zone that defines "today" for `google_health_steps_today` (e.g. `Europe/Berlin`) |
| `GOOGLE_HEALTH_API_URL` | `https://health.googleapis.com` | API base URL; change only for testing |
| `GOOGLE_OAUTH_AUTH_URL`, `GOOGLE_OAUTH_TOKEN_URL` | Google's endpoints | OAuth endpoints; change only for testing |

Commands: `serve` (default) runs the exporter, `login [-listen 127.0.0.1:8085]` runs the one-time OAuth login.

## Endpoints

- `/metrics`: Prometheus metrics from the last poll. Empty until the first poll, which starts at launch, has finished.
- `/healthz`: liveness, always `ok`.

Neither endpoint has authentication, and `/metrics` exposes your health data. Don't make the port
reachable from untrusted networks: see [Securing /metrics](deployment.md#securing-metrics).

## Metrics

| Metric | Labels | Description |
| --- | --- | --- |
| `google_health_heart_rate_bpm` | – | Newest heart rate reading within `LOOKBACK` |
| `google_health_resting_heart_rate_bpm` | – | Newest daily resting heart rate within `LOOKBACK` |
| `google_health_hrv_rmssd_milliseconds` | – | Newest HRV reading (RMSSD) within `LOOKBACK` |
| `google_health_steps_today` | – | Steps since local midnight |
| `google_health_last_sample_timestamp_seconds` | `data_type` | Unix time of the reading behind each value metric. Resting heart rate uses midnight of its day. |
| `google_health_query_success` | `data_type` | 1 if the last poll of the data type succeeded, else 0 |
| `google_health_last_poll_timestamp_seconds` | – | Unix time of the last poll |

A value metric is missing when there is no reading in the window. That is not an error:
`google_health_query_success` stays 1. The usual Go and process metrics are exported too.

The exporter reports the newest reading per poll, not every reading. With heart rate stored every
second, the Grafana graph therefore has one point per poll interval.

**Blood pressure** is not available: the Google Health API v4 has no blood-pressure data type.

## Prometheus

Scrapes are cheap, so use whatever interval suits your Prometheus:

```yaml
scrape_configs:
  - job_name: google-health
    scrape_interval: 60s
    static_configs:
      - targets: ['google-health-exporter:8080']
```

## Grafana

Import [`dashboards/google-health.json`](../dashboards/google-health.json) (*Dashboards → New →
Import*) and pick your Prometheus data source. It shows the current values, the age of the newest
reading, poll health, and graphs of heart rate, resting heart rate, HRV and the running daily step
total (it resets at midnight, so each peak is a day's total).

## Example alerts

```yaml
groups:
  - name: google-health
    rules:
      - alert: GoogleHealthQueryFailing
        expr: google_health_query_success == 0
        for: 30m
        annotations:
          summary: 'Google Health API query for {{ $labels.data_type }} keeps failing (token expired?)'
      - alert: GoogleHealthPollStuck
        expr: time() - google_health_last_poll_timestamp_seconds > 3 * 300
        for: 5m
        annotations:
          summary: 'The exporter has not polled the API for three poll intervals'
      # The second part keeps firing once the newest reading is older than
      # LOOKBACK: the query still succeeds, but returns no sample. With
      # LOOKBACK below 6h it fires earlier than the 6 hours in the summary.
      - alert: GoogleHealthDataStale
        expr: |
          time() - google_health_last_sample_timestamp_seconds{data_type="heart-rate"} > 6 * 3600
          or (
            google_health_query_success{data_type="heart-rate"} == 1
            unless google_health_last_sample_timestamp_seconds{data_type="heart-rate"}
          )
        for: 30m
        annotations:
          summary: 'No new heart rate reading for 6 hours: check the phone sync'
```
