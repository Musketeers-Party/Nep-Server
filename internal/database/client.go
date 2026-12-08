package database

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/postgrest"
)

func Open(projectURL, serverKey string) (*postgrest.Client, error) {
	return postgrest.New(projectURL, serverKey,
		configuration.WithHTTPClient(&http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}),
		configuration.WithRetry(false))
}

func Ready(ctx context.Context, client *postgrest.Client) error {
	row, _, err := postgrest.CollectSingle(ctx, client, postgrest.From[struct {
		Ready bool `json:"ready"`
	}]("nep_readiness").Select("ready").Limit(1))
	if err == nil && !row.Ready {
		return errors.New("database is not ready")
	}
	return err
}
