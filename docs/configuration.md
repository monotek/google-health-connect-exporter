# Configuration and metrics

## How it polls

The exporter queries the Google Health API in the background every `POLL_INTERVAL` and keeps the
last result in memory. Prometheus scrapes are served from that result and never call Google. So the
API load stays the same however often, and from however many Prometheus servers, it is scraped.

One poll costs one API call per data type, about 40 with all of them enabled, plus one per extra
page (rarely needed). At most 8 calls run at once. Google allows 300 requests per user per minute,
so the default `POLL_INTERVAL=5m` uses about 8 a minute, and even `1m` stays below the limit. New
data only arrives when the phone syncs, so five minutes loses little. Use `DATA_TYPES` to poll only
what your devices record.

## Environment variables

| Variable | Default | Description |
| --- | --- | --- |
| `GOOGLE_CLIENT_ID` | *required* | OAuth client ID ([setup](google-cloud-setup.md)) |
| `GOOGLE_CLIENT_SECRET` | *required* | OAuth client secret |
| `GOOGLE_REFRESH_TOKEN` | – | Refresh token. When unset, the exporter reads `GOOGLE_TOKEN_FILE`. |
| `GOOGLE_TOKEN_FILE` | `token.json` (`/data/token.json` in the image) | Token file written by `login` and read by `serve` |
| `POLL_INTERVAL` | `5m` | How often to query the API (Go duration) |
| `LOOKBACK` | `24h` | How far back to look for data recorded all the time: heart rate, HRV, SpO2, sleep, daily summaries (Go duration) |
| `SPARSE_LOOKBACK` | `720h` (30 days) | How far back to look for data recorded now and then: weight, body measurements, VO2 max, running metrics, workouts, mindfulness, ECG, notifications |
| `DATA_TYPES` | all | Comma-separated data types to poll, e.g. `heart-rate,steps,sleep`. `login` requests only the scopes they need. |
| `LISTEN_ADDRESS` | `:8080` | Address of the HTTP server |
| `TZ` | system | Time zone that defines "today" for the `*_today` metrics and the days of daily data (e.g. `Europe/Berlin`) |
| `GOOGLE_HEALTH_API_URL` | `https://health.googleapis.com` | API base URL; change only for testing |
| `GOOGLE_OAUTH_AUTH_URL`, `GOOGLE_OAUTH_TOKEN_URL` | Google's endpoints | OAuth endpoints; change only for testing |

Commands: `serve` (default) runs the exporter, `login [-listen 127.0.0.1:8085]` runs the one-time OAuth login.

## Endpoints

- `/metrics`: Prometheus metrics from the last poll. Empty until the first poll, which starts at launch, has finished.
- `/healthz`: liveness, always `ok`.

Neither endpoint has authentication, and `/metrics` exposes your health data. Don't make the port
reachable from untrusted networks: see [Securing /metrics](deployment.md#securing-metrics).

## Metrics

Each data type has its own metrics; the table lists them by data type (the `DATA_TYPES` name).
"Newest" metrics show the newest reading in their lookback window, `*_today` metrics sum the day
since local midnight. Percentages are exported as ratios from 0 to 1. Label values are the API's
enum values in lower case.

**Heart and breathing** (`LOOKBACK`)

| Data type | Metrics |
| --- | --- |
| `heart-rate` | `google_health_heart_rate_bpm` |
| `heart-rate-variability` | `google_health_hrv_rmssd_milliseconds` |
| `daily-resting-heart-rate` | `google_health_resting_heart_rate_bpm` |
| `daily-heart-rate-variability` | `google_health_daily_hrv_milliseconds`, `google_health_daily_hrv_deep_sleep_rmssd_milliseconds`, `google_health_daily_non_rem_heart_rate_bpm`, `google_health_daily_hrv_entropy` |
| `daily-heart-rate-zones` | `google_health_heart_rate_zone_min_bpm{zone}`, `google_health_heart_rate_zone_max_bpm{zone}` |
| `oxygen-saturation` | `google_health_oxygen_saturation_ratio` |
| `daily-oxygen-saturation` | `google_health_daily_oxygen_saturation_ratio{stat="average\|lower_bound\|upper_bound"}` |
| `daily-respiratory-rate` | `google_health_daily_respiratory_rate_breaths_per_minute` |
| `respiratory-rate-sleep-summary` | `google_health_sleep_respiratory_rate_breaths_per_minute` |
| `skin-temperature-sensors` | `google_health_skin_temperature_celsius` |
| `daily-sleep-temperature-derivations` | `google_health_sleep_temperature_celsius{stat="nightly\|baseline"}` |

**Sleep** (`LOOKBACK`, needs the sleep scope)

| Data type | Metrics |
| --- | --- |
| `sleep` | `google_health_sleep_asleep_seconds`, `google_health_sleep_awake_seconds`, `google_health_sleep_period_seconds`, `google_health_sleep_latency_seconds`, `google_health_sleep_stage_seconds{stage}` |

**Body and fitness** (`SPARSE_LOOKBACK`)

| Data type | Metrics |
| --- | --- |
| `weight` | `google_health_weight_grams` |
| `body-fat` | `google_health_body_fat_ratio` |
| `height` | `google_health_height_meters` |
| `blood-glucose` | `google_health_blood_glucose_mg_per_dl` |
| `core-body-temperature` | `google_health_body_temperature_celsius` |
| `vo2-max`, `daily-vo2-max`, `run-vo2-max` | `google_health_vo2_max_ml_per_kg_min`, `google_health_daily_vo2_max_ml_per_kg_min`, `google_health_run_vo2_max_ml_per_kg_min` |
| `speed`, `step-cadence`, `stride-length`, `running-vertical-oscillation` | `google_health_speed_meters_per_second`, `google_health_step_cadence_steps_per_minute`, `google_health_stride_length_meters`, `google_health_running_vertical_oscillation_meters` |
| `exercise` | last workout: `google_health_exercise_active_seconds`, `google_health_exercise_energy_kilocalories`, `google_health_exercise_distance_meters`, `google_health_exercise_steps`, `google_health_exercise_heart_rate_bpm`, `google_health_exercise_info{exercise_type,name}` (always 1) |
| `mindfulness-session` | last session: `google_health_mindfulness_session_seconds`, `google_health_mindfulness_heart_rate_bpm` (needs the mindfulness scope; the heart rate also needs the health metrics scope) |
| `electrocardiogram` | last ECG: `google_health_ecg_heart_rate_bpm`, `google_health_ecg_info{classification}` (always 1; needs the ECG scope) |
| `heart-rate-notification` | `google_health_heart_rate_notifications{type="high\|low"}`: count in the window |
| `irregular-rhythm-notification` | `google_health_irregular_rhythm_notifications`: count in the window (needs the IRN scope) |

**Daily totals** (since local midnight; durations count only the part of an interval after midnight)

| Data type | Metrics |
| --- | --- |
| `steps` | `google_health_steps_today` |
| `distance` | `google_health_distance_today_meters` |
| `floors` | `google_health_floors_today` |
| `altitude` | `google_health_altitude_gain_today_meters` |
| `active-energy-burned` | `google_health_active_energy_burned_today_kilocalories` |
| `active-minutes` | `google_health_active_time_today_seconds{level}` |
| `active-zone-minutes` | `google_health_active_zone_minutes_today{zone}`: a point score, not a duration (a cardio or peak minute counts 2) |
| `activity-level` | `google_health_activity_level_today_seconds{level}` |
| `sedentary-period` | `google_health_sedentary_today_seconds` |
| `time-in-heart-rate-zone` | `google_health_heart_rate_zone_today_seconds{zone}` |
| `swim-lengths-data` | `google_health_swim_lengths_today`, `google_health_swim_strokes_today` |
| `hydration-log` | `google_health_hydration_today_liters` (needs the nutrition scope) |
| `nutrition-log` | `google_health_nutrition_today_kilocalories`, `google_health_nutrition_today_grams{nutrient="carbohydrate\|fat\|protein"}` (needs the nutrition scope) |

**Poll status**

| Metric | Labels | Description |
| --- | --- | --- |
| `google_health_last_sample_timestamp_seconds` | `data_type` | Unix time of the reading behind a data type's "newest" metrics (daily data: midnight of its day; notifications: the newest one) |
| `google_health_query_success` | `data_type` | 1 if the last poll of the data type succeeded, else 0 |
| `google_health_last_poll_timestamp_seconds` | – | Unix time of the last poll |

A "newest" metric is missing when there is no reading in the window. That is not an error:
`google_health_query_success` stays 1. Most data types stay empty unless a device or app writes
them to Health Connect: a Hilo band alone gives heart rate data, the phone adds steps, distance and
floors. The usual Go and process metrics are exported too.

The exporter reports the newest reading per poll, not every reading. With heart rate stored every
second, the Grafana graph therefore has one point per poll interval.

The request filters for the data types beyond heart rate, HRV, resting heart rate and steps follow
the API reference but haven't been checked against live data yet. If a data type reports
`google_health_query_success 0`, the exporter log shows the API's error message: please open an
issue with it.

**Not available**:

- blood pressure: the API v4 has no such data type;
- `total-calories` and `calories-in-heart-rate-zone`: only offered as roll-ups, whose value fields
  the API reference doesn't document yet;
- `basal-energy-burned`: appears in the API reference but not in the list of supported data types;
- `food` and `food-measurement-unit`: food catalogs, not measurements;
- mood, symptoms, menstrual periods and ovulation tests: the API can only write them.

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
reading, poll health, and graphs of heart rate, HRV, SpO2, sleep, weight and the running daily totals
(they reset at midnight, so each peak is a day's total). Panels without data stay empty.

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
