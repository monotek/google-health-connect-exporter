# google-health-connect-exporter

Prometheus exporter for health data from the [Google Health API](https://developers.google.com/health)
(v4): heart rate, resting heart rate, HRV and steps. Built for a Hilo band (formerly Aktiia), but it
works with anything that syncs to Google Health.

It polls the API in the background (every 5 minutes by default) and serves the last result, so
Prometheus scrapes never add API calls. A [Grafana dashboard](dashboards/google-health.json) is included.

```text
Hilo band ─▶ Hilo app ─▶ Health Connect ─▶ Google Health app ─▶ Google Health API ─▶ exporter :8080/metrics ─▶ Prometheus ─▶ Grafana
             (Android, subscription)       (cloud sync)                                (OAuth refresh token)
```

## Quick start

1. Create an OAuth client and enable the API: [docs/google-cloud-setup.md](docs/google-cloud-setup.md).
2. Log in once:
   ```sh
   export GOOGLE_CLIENT_ID='...' GOOGLE_CLIENT_SECRET='...'
   make login
   ```
3. Run it and look at the metrics:
   ```sh
   make run
   curl -s localhost:8080/metrics | grep '^google_health'
   ```

## Metrics

| Metric | Description |
| --- | --- |
| `google_health_heart_rate_bpm` | Newest heart rate reading |
| `google_health_resting_heart_rate_bpm` | Newest daily resting heart rate |
| `google_health_hrv_rmssd_milliseconds` | Newest HRV reading (RMSSD) |
| `google_health_steps_today` | Steps since local midnight |
| `google_health_last_sample_timestamp_seconds{data_type}` | Time of the reading behind each value |
| `google_health_query_success{data_type}` | Whether the last API poll worked |
| `google_health_last_poll_timestamp_seconds` | Time of the last API poll |

## Limitations

- **No blood pressure**: the Google Health API v4 has no blood-pressure data type. Getting it would
  mean parsing Health Connect's Google Drive backup instead.
- In the OAuth app's *Testing* status, refresh tokens expire after 7 days
  ([details](docs/google-cloud-setup.md#testing-vs-production-the-7-day-expiry)).
- Data is only as fresh as the phone's sync to Google Health.

## Documentation

- [Google Cloud setup](docs/google-cloud-setup.md): OAuth client, scopes, refresh token
- [Configuration and metrics](docs/configuration.md): polling, environment variables, Prometheus, Grafana, alerts
- [Deployment](docs/deployment.md): Docker and Kubernetes
- [Development](docs/development.md): make targets, layout, tests, CI and releases
