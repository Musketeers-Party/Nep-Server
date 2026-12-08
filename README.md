# Nép Server

Gin serves `/v1`. In `internal/auth`, `internal/gems`, and `internal/telemetry`, each module wires a handler to its service and repository. The handler owns HTTP input/output, the service owns feature rules, and the repository owns that feature’s storage calls. `internal/database` initializes the shared Supabase client. SQL lives in `migrations/`, and shared rate limiting is in `pkg/core/limit.go`.

## Run locally

1. Set `.env` from `.env.example`. `SUPABASE_URL` is the project URL; `SUPABASE_KEY` is a **server-only Supabase secret key**, not the mobile publishable key. Keep the Gem tables in the private `nep` schema; leave only the service-role RPCs and views in exposed `public`. Configure anonymous Auth and an asymmetric signing key (ES256 or RS256) on the Supabase project.
2. Install Goose with `go install github.com/pressly/goose/v3/cmd/goose@v3.26.0`. With a migration-capable PostgreSQL connection URI in `GOOSE_DBSTRING`, run `goose -dir migrations postgres up`. The runtime uses PostgREST and does not need that connection URI. On a local PostgreSQL instance without Supabase, create `anon`, `authenticated`, and `service_role` first. `goose -dir migrations postgres down` rolls back one migration; rolling back the initial schema deletes Gem data.
3. Run `go run ./cmd/server` (or `docker compose up --build`). Confirm DB readiness with `curl -f http://localhost:8080/healthz`. Put the server behind HTTPS for mobile use. The per-process login limiter uses the direct peer IP; deployments behind a reverse proxy should enforce a per-client limit there.

Set `AUTH_SIGNING_SECRET` to a high-entropy secret of at least 32 bytes to enable password registration and login. To provision a tester from the server, pass the password on stdin rather than the command line (Bash example):

```bash
read -rs -p 'New tester password: ' password
printf '%s\n' "$password" | go run ./cmd/server create-user pilot-tester
unset password
```

- `POST /v1/auth/register` takes `username` and `password` and returns the new profile. Usernames are normalized to lowercase; passwords must be 12–72 bytes. A duplicate username returns `409 USERNAME_TAKEN`.
- `POST /v1/auth/login` takes the same fields and returns a one-hour bearer token.
- `GET /v1/auth/me` takes `Authorization: Bearer <token>` and returns `id`, optional `username`, and `anonymous`. It accepts either a Nép login token or a Supabase token and never returns the password hash.

## JSON responses

Every JSON API response has `code` and `messages` (a string), with `data` when there is a payload. Use the HTTP status and `code` for frontend decisions; `messages` is human-readable. Read login tokens from `data.access_token` and nearby results from `data` (an array).

```json
{"code":"SUCCESS","messages":"Login successful","data":{"access_token":"...","token_type":"Bearer","expires_in":3600}}
```

```json
{"code":"UNAUTHORIZED","messages":"Invalid credentials or bearer token"}
```

## Gem operations

Use the `nep` schema from a separate operator session, never from the mobile app. Add reviewed public zones via `nep.zones`. Seed with `author_id` and `request_id` both null, coordinates inside the approved zone and explicit timestamps. `nep.reports` is the moderation queue; an authorized operator can hide a Gem by setting `nep.gems.hidden_at`. Avoid refreshing a seed by modifying user Gem rows.

See [specs.md](specs.md) for routes and error codes. Coordinates are numeric `latitude`/`longitude`; a fix also includes `accuracy_m` and UTC `captured_at`. The nearby and unlock request bodies are the coordinate/fix objects themselves. The create request uses `{ "category": "story", "message": "...", "request_id": "<uuid>", "fix": { ... } }`. Retry with the same request ID, original position, category and message.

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

Send to `POST /v1/telemetry` with a bearer token and a current timestamp. A `200 SUCCESS` response without `data` acknowledges storage; on `503`, retry the identical event. Gem requests do not depend on InfluxDB.

## Checks

Open [Swagger UI](http://localhost:8080/docs/index.html) while the server is running, or fetch the spec at `/docs/doc.json`. To try a protected route, select **Authorize** and enter `Bearer <access_token>` using a token from password login or Supabase Auth.

Regenerate `docs/docs.go` after changing API annotations or models:

```sh
go tool swag init -g cmd/server/main.go --parseInternal --outputTypes go
```

Run `go test ./...`, `go test -race ./...`, and `go build ./...`. Run `psql "$GOOSE_DBSTRING" -v ON_ERROR_STOP=1 -f migrations/checks/pilot.sql` against a **test DB** after applying the migrations; the script rolls back all fixtures.
