# Nép Server

Gin serves `/v1`. In `internal/auth`, `internal/gems`, and `internal/telemetry`, each module wires a handler to its service and repository. The handler owns HTTP input/output, the service owns feature rules, and the repository owns that feature’s storage calls. `internal/database` initializes the shared Supabase client. SQL lives in `migrations/`, and shared rate limiting is in `pkg/core/limit.go`.

## Run locally

1. Set `.env` from `.env.example`. `SUPABASE_URL` is the project URL; `SUPABASE_KEY` is a **server-only Supabase secret key**, not the mobile publishable key. Keep the Gem tables in the private `nep` schema; leave only the service-role RPCs and views in exposed `public`. Configure anonymous Auth and an asymmetric signing key (ES256 or RS256) on the Supabase project.
2. Put the Supabase PostgreSQL connection URI in `GOOSE_DBSTRING` or on its own line in local `db.pass`, then run `./migrate.sh`. The script checks that the URI targets the project in `SUPABASE_URL` and applies pending migrations with pinned Goose. The running API uses PostgREST and does not need the connection URI. For a local PostgreSQL test database without Supabase, create `anon`, `authenticated`, and `service_role` first and run Goose directly.
3. Run `go run ./cmd/server` (or `docker compose up --build`). Confirm DB readiness with `curl -f http://localhost:8080/healthz`. Put the server behind HTTPS for mobile use. The per-process login limiter uses the direct peer IP; deployments behind a reverse proxy should enforce a per-client limit there.

Set `AUTH_SIGNING_SECRET` to a high-entropy secret of at least 32 ASCII characters to enable password registration and login. To provision a tester from the server, pass the password on stdin rather than the command line (Bash example):

```bash
read -rs -p 'New tester password: ' password
printf '%s\n' "$password" | go run ./cmd/server create-user pilot-tester
unset password
```

Auth accepts `application/x-www-form-urlencoded`; existing JSON clients are also supported. Apply migration `00004` before deploying these endpoints.

- `POST /v1/auth/register`: send a password of 6–12 characters and at least one of `username` or `email`. Identifiers are normalized to lowercase. Duplicates return `409 USERNAME_TAKEN` or `409 EMAIL_TAKEN`. Email is a sign-in identifier and is not verified.
- `POST /v1/auth/login`: send one `identifier` (a username or email) and `password` to get a one-hour bearer token. The legacy `username` field and the explicit `email` field also work in place of `identifier`.
- `PATCH /v1/auth/password`: with a Nép password-account bearer token, send `current_password` and `new_password` (6–12 characters) as form fields or JSON. A wrong current password returns `403 INVALID_CURRENT_PASSWORD`. Requires migration `00006_change_password.sql`. Existing access tokens expire on their normal schedule.

```sh
curl http://localhost:8080/v1/auth/login \
  --data-urlencode 'identifier=pilot@example.org' \
  --data-urlencode 'password=example123'
```

## JSON responses

Every JSON API response has `code` and `messages` (a string), with `data` when there is a payload. Use the HTTP status and `code` for frontend decisions; `messages` is human-readable. Read login tokens from `data.access_token` and nearby results from `data` (an array).

```json
{"code":"SUCCESS","messages":"Login successful","data":{"access_token":"...","token_type":"Bearer","expires_in":3600}}
```

```json
{"code":"UNAUTHORIZED","messages":"Invalid credentials or bearer token"}
```

## Profiles and avatars

Apply migration `00005_user_profiles.sql`. With a bearer token:

- `PATCH /v1/users/me` takes `{"username":"new-name"}`. This changes the login username for Nép password accounts; for Supabase users it sets a display username.
- `POST /v1/users/me/avatar` takes a multipart file named `avatar` (JPEG or PNG up to 2 MiB and 2048 × 2048 pixels). The response includes the public `data.avatar_url`.
- `GET /v1/users/me` returns the current profile with `id`, `anonymous`, `role`, any stored username or email, and `data.avatar_url` when an avatar has been uploaded. It accepts either a Nép login token or a Supabase token.

To enable uploads, create a public `avatars` bucket in Supabase Storage and set `AVATAR_S3_ENDPOINT`, `AVATAR_S3_REGION`, `AVATAR_S3_ACCESS_KEY_ID`, and `AVATAR_S3_SECRET_ACCESS_KEY` using the project’s S3 connection settings. Keep the S3 keys on the backend. Public access is for reading avatar images; the app uploads only through the authenticated API. Without the S3 settings, profiles still work and avatar uploads return `503`.

## API access control

Apply `00007_account_roles.sql` before deploying. [The JSON policy](internal/rbac/policy.json) uses Gin route templates, such as `POST:/v1/gems/:id/unlock`. `guest` can use public routes, `user` inherits those permissions and can use the app, and `admin` can access any registered route. Object-level rules still apply. Update the policy when adding routes and rebuild the server.

New password accounts default to `user`; verified Supabase sessions, including anonymous sessions, are also `user`. Only a database operator can promote a Nép password account:

```sql
UPDATE nep.accounts SET role = 'admin'
WHERE id = 'REPLACE_WITH_ACCOUNT_UUID';
```

Set `role = 'user'` to revoke admin access. The server reads the current role for password accounts on each protected request, so changes take effect without reissuing tokens. Missing or invalid credentials return `401`; a valid account without permission receives `403`.

## Gem operations

Use the `nep` schema from a separate operator session, never from the mobile app. Add reviewed public zones via `nep.zones`. Seed with `author_id` and `request_id` both null, coordinates inside the approved zone and explicit timestamps. `nep.reports` is the moderation queue; an authorized operator can hide a Gem by setting `nep.gems.hidden_at`. Avoid refreshing a seed by modifying user Gem rows.

See [specs.md](specs.md) for routes and error codes. Coordinates are numeric `latitude`/`longitude`; a fix also includes `accuracy_m` and `captured_at` as an RFC 3339 date-time (for example, `2026-12-08T06:11:02Z`). Send the actual GPS capture time, no more than 30 seconds old. The nearby and unlock request bodies are the coordinate/fix objects themselves. The create request uses `{ "category": "story", "message": "...", "request_id": "<uuid>", "fix": { ... } }`. Retry with the same request ID, original position, category and message.

## Telemetry

Set `INFLUX_URL`, `INFLUX_ORG`, `INFLUX_BUCKET`, and a bucket-scoped `INFLUX_TOKEN` with write access. Give Grafana a different, read-only token. `APP_ENV=qa` is the default; use `pilot` only for field releases.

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

Open [Swagger UI](http://localhost:8080/docs/index.html) while the server is running, or fetch the spec at `/docs/doc.json`. To try a protected route, select **Authorize** and enter `Bearer <access_token>` using a token from password login or Supabase Auth.

Regenerate `docs/docs.go` after changing API annotations or models:

```sh
go tool swag init -g cmd/server/main.go --parseInternal --outputTypes go
```

Run `go test ./...`, `go test -race ./...`, and `go build ./...`. Run `psql "$GOOSE_DBSTRING" -v ON_ERROR_STOP=1 -f migrations/checks/pilot.sql` against a **test DB** after applying the migrations; the script rolls back all fixtures.
