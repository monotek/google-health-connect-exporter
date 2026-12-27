# Development

Requires Go (version in `go.mod`), Docker for images and
[golangci-lint](https://golangci-lint.run/) for `make lint`.

## Make targets

Run `make help` for the list:

| Target | What it does |
| --- | --- |
| `make build` | Binary in `bin/` with the Git version stamped in |
| `make run` | `go run ./cmd serve` |
| `make login` | One-time OAuth login, writes `token.json` |
| `make test` | Unit tests with the race detector |
| `make e2e` | End-to-end tests: builds the binary and runs it against a fake Google |
| `make vet` / `make lint` | `go vet` / golangci-lint |
| `make vuln` | govulncheck, pinned version |
| `make image` | Container image `google-health-exporter:dev` |

## Layout

| Path | Contents |
| --- | --- |
| `cmd/` | `main.go` (commands, HTTP server, wiring) and `config.go` (environment variables) |
| `internal/healthapi/` | Client for the Google Health API v4 (`dataPoints` list and reconcile) |
| `internal/collector/` | Background poller and Prometheus collector serving the last poll |
| `internal/auth/` | OAuth loopback login with PKCE, token file, authorized API client, token-endpoint client without redirects |
| `e2e/` | End-to-end tests (build tag `e2e`) |
| `dashboards/` | Example Grafana dashboard |

## Tests

Tests run against in-process fake servers and never call Google:

- `internal/healthapi`: request paths, AIP-160 filters, paging, int64 values sent as JSON strings, API errors,
  and an API-shaped JSON fixture per data type that must decode into the expected values.
- `internal/collector`: metric names and values, lookback and local-midnight windows, per-type failures,
  scrapes served from the last poll without API calls, at most 8 API calls at once, and a poll that
  ends when cancelled with calls still queued.
- `internal/auth`: callback state check, code exchange with PKCE, denied consent, token file permissions,
  refresh deadlines, and no credentials sent across redirects (API client, code exchange, refresh).
- `cmd`: environment parsing and defaults.
- `e2e` (`make e2e`): runs the built binary against one fake server for OAuth and the Health API. It plays
  the browser for `login`, checks the token file, then starts `serve`. The fake hands out an access
  token that is already expired, so `serve` must use the refresh token, and the fake API accepts
  only the refreshed token. A second test checks that a revoked refresh token shows up as
  `google_health_query_success 0`.

## API notes

- `GET /v4/users/me/dataTypes/{type}/dataPoints` (list) returns data points newest first, so
  `pageSize=1` gives the latest reading, usually in one call. `Newest` uses it for every data type.
  A page may come back empty with a `nextPageToken` before the results end (AIP-158), so the client
  follows up to 10 empty pages before it reports an error.
- `All` (daily totals and notification counts) uses `GET .../dataPoints:reconcile` for every data
  type that supports it. Reconcile merges overlapping sources (phone and wearable) instead of
  returning both, so sums don't count anything twice. ECG and irregular rhythm notifications have no
  reconcile and use list.
- Some data types exist only in `v4beta` (`/v4beta/users/me/...`); `specs` marks them.
- The filter's time field depends on the data type: `sample_time.physical_time` for samples,
  `interval.start_time` for intervals, `date` for daily data, `interval.civil_start_time` (local
  time, no zone) for sessions, and `interval.end_time` for sleep.
- Filter field names are snake_case (`heart_rate.sample_time.physical_time`) while the path uses
  kebab-case (`heart-rate`). Hyphens in the filter cause HTTP 400.
- int64 fields (`beatsPerMinute`, `count`) arrive as JSON strings; HRV values are plain numbers.
- Adding a data type:
  1. add it to `specs` in `internal/healthapi/datatypes.go` with its kind (which time field the
     filter uses), scope, whether it's v4beta-only and whether it supports reconcile;
  2. add its JSON struct to `DataPoint` in `internal/healthapi/types.go` (only the fields you use),
     plus an API-shaped fixture in `decodeFixtures` in `internal/healthapi/fixtures_test.go` (the test
     fails without one);
  3. add it to `signals` in `internal/collector/signals.go`: its window (`recent`, `sparse` or
     `today`) and how its points turn into metrics, plus a worked example in `TestSignals` (the test
     fails without one);
  4. list its metrics in [configuration.md](configuration.md#metrics).
  `login` picks up its scope from `specs`.

## CI and releases

- `.github/workflows/ci.yaml` runs golangci-lint, `make test`, `make e2e`, `make vuln` and a Docker
  build without push on every pull request and on pushes to `main`.
- Dependabot updates Go modules, base images (pinned by digest) and actions (pinned by SHA) weekly.
  CI uses the `toolchain` line in `go.mod`, so keep it at the Go version of the `golang` builder
  image: when a Dependabot PR moves the image to a new patch release, bump the line in that PR.
  The `dependabot-auto-merge` job squash-merges each Dependabot PR, major updates included, once
  `ci` passed. It needs no setup. Its merge, made with `GITHUB_TOKEN`, triggers no push workflows,
  so the job then starts CI and Release Drafter on `main` through `workflow_dispatch`.
- `.github/workflows/release-drafter.yaml` keeps a draft release up to date with every merged PR.
  It labels PRs from their conventional-commit title (`feat` → minor, `fix`/`chore`/`docs` → patch,
  `!` → major), which also picks the next version.
- To release, review the draft under *Releases* and publish it. `.github/workflows/release.yaml` then
  pushes the multi-arch image to GHCR. After the first release, make the package public under
  *Packages → Package settings* if others should pull it without logging in.
