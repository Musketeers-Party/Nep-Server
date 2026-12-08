# Nep-Server

## Local verification

- From the module root, run `go test ./...`, `go build ./...`, and `go run ./cmd/server`. Set the server-only Supabase key via `.env` or the environment, and apply `migrations/` before checking `/healthz`.
- `internal/database` initializes the shared Supabase client. Each feature owns its `model.go`, `repository.go` (query builder/RPC or InfluxDB), `service.go` (business logic), and `handler.go` (Gin input/output). Keep SQL in Goose migrations: Gem tables live in private `nep`, and only `service_role` can call the public RPCs.

## HTTP wiring

- The server uses `RegisterAt` with `/v1`; feature `module.go` files register relative paths. The legacy `Registry.Register` still defaults to `/api`.
- JSON endpoints use `BaseHandler.JSON` and `RespondError` for `{code,messages,data?}`. Reuse codes from `internal/utils/code.go` and omit `data` when absent. Telemetry success is `204` with no body. Return immediately if `DecodeJSON` returns `false`.
- Use `core.Limit` for per-key, per-process request limits; modules choose the key and quota.
- Register new public or user routes in `internal/rbac/policy.json` using `METHOD:Gin route template`. Gin only accepts Supabase Auth access tokens. Roles come from `nep.account_roles`; Supabase users without an override default to `user`.
- After updating API annotations or models, regenerate `docs/docs.go` with `go tool swag init -g cmd/server/main.go --parseInternal --outputTypes go`. The server exposes the generated Swagger spec at `/docs/doc.json`.
