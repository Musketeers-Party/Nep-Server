# Nep-Server

## Local verification

- Run Go commands from the module root (`module nep-server`, Go `1.27.4`). Use `go test ./...` and `go build ./...`. There are no tests yet; these checks compile the shared packages.
- `cmd/server/` and `internal/` are scaffolding. `go run ./cmd/server` cannot start a server until a `main` package is added. `.env.example` lists `PORT`, `SUPABASE_URL`, and `SUPABASE_KEY`, but nothing currently loads them or connects to Supabase. `go.mod` lists two Supabase client families; neither is wired in.

## HTTP wiring

- The Gin registry in `pkg/module/registry.go` creates `/api` and passes that group to each `Module.Register(*gin.RouterGroup)`. Register routes relative to that group so `/api` is not repeated.
- `pkg/core.BaseHandler` wraps JSON in `APIResponse`; error helpers log the underlying error and send a generic message. `BindJSON` writes a `400` and returns `false` on failure, so the caller must return immediately.
