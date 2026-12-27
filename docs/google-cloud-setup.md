# Google Cloud setup: OAuth client and refresh token

The exporter reads your personal health data, so Google requires OAuth 2.0 user consent.
**API keys do not work**: they identify a project, not a user, and the Google Health API
rejects them for user data. You need an OAuth client (client ID and client secret) and a
refresh token that you obtain once with the exporter's `login` command.

Official references: [Google Health API setup](https://developers.google.com/health/setup),
[scopes](https://developers.google.com/health/scopes),
[OAuth for desktop apps](https://developers.google.com/identity/protocols/oauth2/native-app).

## 0. Prerequisites

- A personal Google account. Google Workspace accounts are not supported by the Google Health API.
- On the Android phone:
  1. The Hilo app writes its measurements to Health Connect (needs an active Hilo subscription).
     Check this in *Settings → Health Connect → App permissions → Hilo*.
  2. The Google Health app is installed and signed in with the same Google account, and it may read
     heart rate, HRV and steps from Health Connect. The API returns `ACCOUNT_NOT_LINKED` until you
     have signed in to that app once.

## 1. Create a Google Cloud project

1. Open <https://console.cloud.google.com/projectcreate>.
2. Name it, for example `google-health-exporter`, and create it. Make sure it is selected in the
   project picker for all following steps.

## 2. Enable the Google Health API

1. Go to *APIs & Services → Library*.
2. Search for **Google Health API** and click **Enable**.

## 3. Configure the OAuth consent screen

In *Google Auth Platform* (formerly *APIs & Services → OAuth consent screen*):

1. **Branding**: app name (e.g. `Google Health Exporter`), your e-mail as support and developer contact.
2. **Audience**: user type **External**. Under **Test users**, add your own Google account.
3. **Data Access → Add or remove scopes**: add the scopes for the data you want. If they are not
   listed, paste them into *Manually add scopes*. All of them start with
   `https://www.googleapis.com/auth/googlehealth.`:

   | Scope | Used for |
   |---|---|
   | `health_metrics_and_measurements.readonly` | heart rate, HRV, resting heart rate, SpO2, breathing rate, heart rate zones and notifications, weight, body fat, height, blood glucose, temperatures |
   | `activity_and_fitness.readonly` | steps, distance, floors, altitude, energy burned, active minutes, activity levels, VO2 max, running metrics, swimming, workouts |
   | `sleep.readonly` | sleep |
   | `nutrition.readonly` | hydration and nutrition logs |
   | `mindfulness.readonly` | mindfulness sessions |
   | `ecg.readonly` | ECG recordings |
   | `irn.readonly` | irregular rhythm notifications |

   `login` asks for the scopes of all data types in `DATA_TYPES` (all by default). On the consent
   screen you can untick scopes you don't want to grant; their data types then report
   `google_health_query_success 0`. To stop asking for them, set `DATA_TYPES` to the data types you
   want before `login`.

### Testing vs. production: the 7-day expiry

While the app's publishing status is **Testing**, Google lets **refresh tokens expire after 7 days**.
The exporter then fails with `invalid_grant` and you must run `login` again.

To avoid this, set the publishing status to **In production** (*Audience → Publish app*). For an app
only you use, Google shows an "unverified app" warning during login that you can click through
(*Advanced → Go to … (unsafe)*). Unverified apps are limited to 100 users, which doesn't matter
here. I could not confirm whether Google requires a full verification review for the Health
scopes before production use; if publishing is blocked, stay in Testing and log in weekly.

## 4. Create the OAuth client

In *Google Auth Platform → Clients → Create client*:

**Option A, recommended: Desktop app**

1. Application type: **Desktop app**, name e.g. `exporter-cli`.
2. Create, then copy the **Client ID** and **Client secret** (or download the JSON). Keep the
   downloaded `client_secret_*.json` out of the repository: `.gitignore` and `.dockerignore`
   exclude that name.

Desktop clients accept a redirect to any loopback port, which the `login` command uses
(`http://127.0.0.1:8085/callback` by default).

**Option B: Web application** (use this if Google rejects the Health scopes for a Desktop client)

1. Application type: **Web application**.
2. Under **Authorized redirect URIs** add exactly `http://127.0.0.1:8085/callback`.
   If you change the port with `login -listen`, register that URI instead.
3. Create, then copy the client ID and secret.

Treat the client secret like a password: keep it out of Git and out of container images.

## 5. Log in once and get the refresh token

On a machine with a browser (your laptop, not the server):

```sh
export GOOGLE_CLIENT_ID='1234-abc.apps.googleusercontent.com'
export GOOGLE_CLIENT_SECRET='GOCSPX-...'
make login
```

1. The command prints a consent URL. Open it, choose your account and allow the requested access.
2. Google redirects to `http://127.0.0.1:8085/callback`. The exporter exchanges the code and writes
   `token.json` (mode `0600`, ignored by Git). Set `GOOGLE_TOKEN_FILE` to write it elsewhere.

With a release binary instead of the source, run `google-health-exporter login`.

To give the refresh token to a server as an environment variable:

```sh
jq -r .refresh_token token.json
```

Put that value into `GOOGLE_REFRESH_TOKEN` (for Kubernetes, into a Secret; see
[deployment.md](deployment.md)).

## 6. Check the account link

Right after login, the access token in `token.json` is valid for one hour:

```sh
curl -s -H "Authorization: Bearer $(jq -r .access_token token.json)" https://health.googleapis.com/v4/users/me/identity
```

- A JSON object with your Health user ID: everything works.
- `ACCOUNT_NOT_LINKED`: sign in to the Google Health app on the phone first.
- `MISSING_OAUTH_SCOPE` / HTTP 403 on a metric: a scope from step 3 is missing; add it and log in again.

## Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `google returned no refresh token` | Google only sends one on first consent. The exporter forces `prompt=consent`; if it still happens, remove the app at <https://myaccount.google.com/permissions> and log in again. |
| `invalid_grant` after about a week | Testing-mode token expiry; see step 3. |
| `redirect_uri_mismatch` | Web client without the exact redirect URI from step 4, option B. |
| `access_denied` / "app blocked" | Your account is not in the test users list (step 3). |
| Metrics present but old | The phone hasn't synced: Hilo → Health Connect → Google Health. Check `google_health_last_sample_timestamp_seconds`. |
