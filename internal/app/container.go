package app

import (
	"log/slog"

	"github.com/supabase/supabase-go/postgrest"
	"nep-server/internal/config"
)

// Container holds the shared dependencies created once by the server.
type Container struct {
	Config config.Config
	Logger *slog.Logger
	DB     *postgrest.Client
}
