# Nép Server

Gin serves `/v1`. Auth middleware verifies Supabase sessions and enforces roles. The users, Gems, and telemetry modules own their HTTP handlers, feature rules, and storage calls. `internal/database` initializes the shared Supabase client. SQL lives in `migrations/`, and shared rate limiting is in `pkg/core/limit.go`.

## Run locally

1. Set `.env` from `.env.example`. `SUPABASE_URL` is the project URL; `SUPABASE_KEY` is a **server-only Supabase secret key**, not the mobile publishable key. Keep the Gem tables in the private `nep` schema; leave only the service-role RPCs and views in exposed `public`. Configure anonymous Auth and an asymmetric signing key (ES256 or RS256) on the Supabase project.
2. Put the Supabase PostgreSQL connection URI in `GOOSE_DBSTRING` or on its own line in local `db.pass`, then run `./migrate.sh`. The script checks that the URI targets the project in `SUPABASE_URL` and applies pending migrations with pinned Goose. The running API uses PostgREST and does not need the connection URI. For a local PostgreSQL test database without Supabase, use the roles and `auth.users` stub from [CI](.github/workflows/verify.yml) before running Goose directly.
3. Run `go run ./cmd/server` (or `docker compose up --build`). Confirm DB readiness with `curl -f http://localhost:8080/healthz`. Put the server behind HTTPS for mobile use.

## Mobile authentication

Run `./migrate.sh` with the backend update. Migration `00010` removes the old password table and functions. It refuses to run if any local accounts or profiles remain. Supabase users, profiles and Gems are preserved.

Use the Supabase client in the app with the project URL and **publishable key**:

- Use `supabase.auth.signUp({ email, password })` and `signInWithPassword({ email, password })`, or `signInAnonymously()` for a guest session. If email confirmation is enabled, confirm the email before expecting an access token. Username is a display field, not a sign-in credential.
- Let the SDK persist and refresh the session. Send `Authorization: Bearer <session.access_token>` to Gin for protected routes. The backend does not receive passwords or refresh tokens.
- Use `supabase.auth.updateUser({ password: newPassword })` for password changes, `resetPasswordForEmail` for recovery, and `signOut()` to sign out. Configure the app's recovery/confirmation redirects in Supabase when using deep links.

### Get a bearer token

Use the session returned by Supabase, or call `getSession()` for the current cached session:

```ts
const { data, error } = await supabase.auth.signInWithPassword({ email, password });
if (error) throw error;

const response = await fetch(`${apiBaseUrl}/v1/users/me`, {
  headers: { Authorization: `Bearer ${data.session.access_token}` },
});
```

To test from a terminal without a password account, enable anonymous sign-ins in Supabase and use the project URL and publishable key:

```sh
ACCESS_TOKEN=$(curl -fsS "$SUPABASE_URL/auth/v1/signup" \
  -H "apikey: $SUPABASE_PUBLISHABLE_KEY" \
  -H 'Content-Type: application/json' --data '{}' |
  jq -er '.access_token') &&
curl -fsS http://localhost:8080/v1/users/me \
  -H "Authorization: Bearer $ACCESS_TOKEN"
```

In Swagger at `/docs/index.html`, select **Authorize** and enter `Bearer <access_token>`. Use the session access token, not the project's publishable key, secret key, or refresh token.

### How Gin verifies the token

Gin verifies the JWT signature using the configured Supabase project's public keys at `${SUPABASE_URL}/auth/v1/.well-known/jwks.json`. It selects the key by `kid`, allows only ES256 or RS256, and checks the issuer is exactly `${SUPABASE_URL}/auth/v1`, the audience includes `authenticated`, the token has not expired, and the subject is a valid user UUID. It then checks the user and their current Nép role in the database. A decoded payload or client-supplied role does not grant access.

## JSON responses

Every JSON API response has `code` and `messages` (a string), with `data` when there is a payload. Use the HTTP status and `code` for frontend decisions; `messages` is human-readable. Read nearby results from `data` (an array).

```json
{"code":"SUCCESS","messages":"Nearby Gems loaded","data":[]}
```

```json
{"code":"UNAUTHORIZED","messages":"Invalid or expired bearer token"}
```

## Profiles and avatars

Apply migrations through `00016_auth_user_relations.sql`. `nep.user_profiles.account_id` is both the primary key and a foreign key to `auth.users.id`. Signups create a profile automatically, and migration 16 fills in missing profiles for older accounts. With a bearer token:

- `PATCH /v1/users/me` takes `{"username":"new-name"}`. This changes the display username; Supabase email sign-in is unchanged.
- `POST /v1/users/me/avatar` takes a multipart file named `avatar` (JPEG or PNG up to 2 MiB and 2048 × 2048 pixels). The response includes the public `data.avatar_url`.
- `GET /v1/users/me` returns the current profile with `id`, `anonymous`, any display username or Supabase account email, and `data.avatar_url` when an avatar has been uploaded.

To enable uploads, create a public `avatars` bucket in Supabase Storage and set `AVATAR_S3_ENDPOINT`, `AVATAR_S3_REGION`, `AVATAR_S3_ACCESS_KEY_ID`, and `AVATAR_S3_SECRET_ACCESS_KEY` using the project’s S3 connection settings. Keep the S3 keys on the backend. Public access is for reading avatar images; the app uploads only through the authenticated API. Without the S3 settings, profiles still work and avatar uploads return `503`.

## API access control

[The JSON policy](internal/rbac/policy.json) uses Gin route templates, such as `POST:/v1/gems/:id/unlock`. `guest` can use public routes, `user` inherits those permissions and can use the app, and `admin` can access any registered route. Object-level rules still apply. Update the policy when adding routes and rebuild the server.

Supabase accounts, including anonymous sessions, default to `user`. A database operator can promote a registered Supabase account using its Auth user ID:

```sql
INSERT INTO nep.account_roles (user_id, role)
VALUES ('REPLACE_WITH_SUPABASE_USER_UUID', 'admin')
ON CONFLICT (user_id) DO UPDATE SET role = EXCLUDED.role;
```

Delete the role override to revoke admin access. Gin checks the current role on each protected request, so changes take effect without reissuing tokens. Roles stay server-side. Unauthorized calls to admin-only routes, unknown routes, and unsupported methods all return an empty `404` with no authentication or method hints. Other protected routes still return `401` for missing or invalid credentials and `403` for insufficient access.

### Account deletion and historical data

Deleting an Auth account removes its profile, role and active pass. Payment records keep their session IDs and clear `user_id`. Authored Gems and unlocks block account deletion until explicitly handled; deleting unlocks also deletes the associated ratings and reports. Operator audit IDs remain historical identifiers.

Migration 16 preserves any existing rows with missing Auth users. Check for unvalidated foreign keys after upgrading:

```sql
SELECT conrelid::regclass AS relation, conname
FROM pg_constraint
WHERE connamespace = 'nep'::regnamespace AND contype = 'f' AND NOT convalidated;
```

New writes are checked even if a constraint appears here. Review and reconcile orphaned rows before running `ALTER TABLE <relation> VALIDATE CONSTRAINT <conname>`.

## Free Pass and Pro Pass

Apply migrations through `00017_gem_image_storage.sql`. Signed-in accounts default to **Free Pass**: text-only Gems and up to 10 new Gems per UTC day. Deleted and expired Gems still count for the day they were posted. Replaying the same valid `request_id` does not use another slot. At the cap, creation returns `429 DAILY_GEM_LIMIT`. **Pro Pass** removes the daily cap and enables Gem pictures; ordinary endpoint rate limits still apply. A pass does not change the account's role.

Create a **private** Supabase Storage bucket named `gem-images` in the same project as `avatars`. The server reuses the `AVATAR_S3_*` settings above and needs read, write, and delete access to this bucket. Keep direct client access disabled so Gin can enforce the unlock check. If S3 is unavailable, picture uploads and S3 downloads return `503`; text Gems still work.

New pictures are stored in S3. PostgreSQL stores the object key and content type. Pictures uploaded before migration 17 remain readable from PostgreSQL until replaced. Replacement removes the previous object after the database accepts the new key. Hiding or deleting a Gem blocks access to the picture and retains the underlying object.

- `GET /v1/pass` and `GET /v1/users/me` (under `data.pass`) return `plan` (`free` or `pro`), `can_upload_picture`, `daily_gem_limit` (`null` for Pro), `gems_posted_today`, UTC `resets_at`, and `pro_expires_at` when active.
- Create a Gem with the existing `POST /v1/gems` JSON request. Then use `PUT /v1/gems/:id/image` with one multipart `image` file (JPEG or PNG, up to 2 MiB and 2048 × 2048 pixels). This requires an active Pro Pass and a live Gem owned by the caller. It returns `204`.
- Gem unlock responses include `has_image`. Use authenticated `GET /v1/gems/:id/image` to fetch the picture as bytes. The owner and users who unlocked the live Gem can read it, including after the owner's Pro Pass expires.

### Demo checkout

A registered user can call `POST /v1/pass/checkout` with a bearer token and no body. The server waits five seconds, grants 30 days of Pro Pass or extends an active pass by 30 days, then returns `200` with the same `data` as `GET /v1/pass`. No money is charged. Cancelling during the delay stops the purchase.

Send a UUID in `Idempotency-Key` and reuse it on retries to prevent a second extension. Without a key, each request is a new purchase. Demo passes persist in the configured database.

## Operator console

Apply migration `00014_admin_operations.sql` with `./migrate.sh`, assign an administrator as shown above, and open `/operator` on the API host over HTTPS (or `http://localhost:8080/operator` for local development). Configure `SUPABASE_PUBLISHABLE_KEY` with the project's `sb_publishable_...` key to enable email/password sign-in. The console sends credentials directly to the configured Supabase Auth endpoint. Use the access-token option if signing in through another Supabase flow. The console keeps the access token in memory; lock or leave the page to clear it.

The console opens **Reports** with unresolved reports first. Use **Gems** to edit content and **Users** to restrict or restore access. The operator API uses `Authorization: Bearer <access_token>`. Successful writes return `data.id`. Lists return up to 50 records per page (`?offset=0`, `?offset=50`, up to `10000`).

| Method and path | Operation |
| --- | --- |
| `GET /v1/admin/gems` | List Gems, including hidden and deleted records. |
| `POST /v1/admin/gems`, `PUT /v1/admin/gems/:id` | Supply `category`, `message`, `latitude`, and `longitude`. Creation and moves must be inside an active zone. Optional RFC 3339 `expires_at` defaults to 24 hours on creation and is preserved on edit. |
| `DELETE /v1/admin/gems/:id` | Hide the Gem from the app immediately and retain its record and reports. |
| `GET /v1/admin/reports`, `PATCH /v1/admin/reports/:id` | Review open reports first; send `{"resolved":true}` to resolve or `{"resolved":false}` to reopen. |
| `GET /v1/admin/users`, `PATCH /v1/admin/users/:id` | List manageable accounts; send `{"restricted":true}` to limit an account to public app routes, or `{"restricted":false}` to restore app access. |

Administrator assignment stays in the database. The console does not return account roles, user emails, or reporter identities. Successful mutations are recorded in `nep.admin_audit`.

## Gem operations

Add reviewed public zones via `nep.zones` from a database operator session. Migration `00018_zone_radius.sql` allows `radius_m` values greater than zero and up to 500,000 meters (500 km). Existing zone sizes stay unchanged. Nearby searches still cover 5 km, and unlocking requires a fix within 20 meters. Use the operator console to seed Gems, review reports, and moderate existing Gems.

See [specs.md](specs.md) for routes and error codes. Coordinates are numeric `latitude`/`longitude`; a fix also includes `accuracy_m` and `captured_at` as an RFC 3339 date-time (for example, `2026-12-08T06:11:02Z`). Send the actual GPS capture time, no more than 30 seconds old. The nearby and unlock request bodies are the coordinate/fix objects themselves. To create a Gem, send `{ "category": "story", "message": "...", "fix": { ... } }`; the server returns its generated `data.request_id`. For automatic retries after an unknown outcome, send your own `request_id` on the first attempt and reuse it with the same position, category, message, and expiry. Requests without an ID are treated as new posts.

Optionally set `expires_at` to a future RFC 3339 date-time within 30 days of creation; it defaults to 24 hours. Ratings can adjust the expiry but cannot extend it past 30 days from creation. New Gems reference their Supabase Auth author; the author comes from the token and is not exposed in Gem responses.

## Grafana monitoring

Apply migration `00019_monitoring_counts.sql` with `./migrate.sh` and run `docker compose up -d --build --remove-orphans`. Sign in to [the operator console](http://localhost:8080/operator) as a Nép admin and select **Open Grafana**. The dashboard opens in a new tab at `/operator/grafana/` as a Grafana Viewer. No separate Grafana password is required.

The console exchanges its Supabase bearer token for an opaque, HTTP-only cookie scoped to `/operator/grafana/`. The session expires after 30 minutes or when the Supabase token expires, whichever comes first. Locking the console closes the dashboard tab and requests session revocation. The API checks the current admin role on dashboard and data requests. Sessions live in the API process; after a restart, select **Open Grafana** again.

Keep Grafana on the private Compose network. It trusts the identity header supplied by the API, so publishing port 3000 would bypass operator authentication. For an HTTPS deployment, set `GRAFANA_ROOT_URL` to the external URL including `/operator/grafana/` and forward that path to the API. Outside Compose, set `GRAFANA_URL` to the private Grafana origin and use the same auth proxy and subpath settings as `docker-compose.yml`. Leave `GRAFANA_URL` empty to hide the button.

The [home dashboard](telemetry/grafana/dashboards/telemetry.json) refreshes every minute and shows all data in the configured bucket for the selected time range. The API samples requests, HTTP 5xx responses and uptime every minute. A service-role-only RPC supplies active Gem, open report and account counts. If the RPC fails, the API still sends its process metrics. The first sample arrives after one minute. Audit records remain in PostgreSQL.

## Mobile telemetry

Compose routes `POST /v1/telemetry` to its own InfluxDB 2 instance. On first startup, [the initialization script](telemetry/influxdb/01-tokens.sh) creates separate bucket credentials for API writes and Grafana reads. The default organization is `nep`, bucket `telemetry`, retention 30 days. Set `INFLUX_ORG` and `INFLUX_BUCKET` before the first start to customize them. Keep the named volumes together across restarts; `docker compose down -v` deletes the data and credentials.

Grafana uses a provisioned [read-only data source](telemetry/grafana/provisioning/datasources/influxdb.yaml) to chart mobile events over time and unlock and post outcomes. InfluxDB has no published host port.

For a standalone API, set `INFLUX_URL`, `INFLUX_ORG`, `INFLUX_BUCKET`, and either a bucket-scoped write-only `INFLUX_TOKEN` or `INFLUX_TOKEN_FILE`. Leave these settings blank to run without telemetry.

```json
{
  "events": [
    {
      "event_id": "2089e94d-b16b-4b39-851a-f7a2ac160709",
      "name": "location_permission_result.v1",
      "occurred_at": "2026-12-08T12:00:00Z",
      "app_release": "0.1.0",
      "outcome": "denied"
    }
  ]
}
```

Send to `POST /v1/telemetry` with a bearer token and a current timestamp. `204 No Content` acknowledges storage; there is no response body to parse. Failures still use the JSON envelope. On `503`, retry the identical event. Gem requests do not depend on InfluxDB.

## Checks

Open [Swagger UI](http://localhost:8080/docs/index.html) while the server is running, or fetch the spec at `/docs/doc.json`. To try a protected route, select **Authorize** and enter `Bearer <access_token>` using a Supabase Auth access token.

Regenerate `docs/docs.go` after changing API annotations or models:

```sh
go tool swag init -g cmd/server/main.go --parseInternal --outputTypes go
```

Run `go test ./...`, `go test -race ./...`, and `go build ./...`. Run `psql "$GOOSE_DBSTRING" -v ON_ERROR_STOP=1 -f migrations/checks/pilot.sql` against a **test DB** after applying the migrations; the script rolls back all fixtures.
