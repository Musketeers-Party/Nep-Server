package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"nep-server/internal/config"

	"github.com/supabase/supabase-go/postgrest"
)

type Repository struct {
	db        *postgrest.Client
	endpoint  string
	token     string
	tokenFile string
	client    http.Client
}

func newRepository(cfg config.Config, db *postgrest.Client) *Repository {
	if cfg.InfluxURL == "" {
		return nil
	}
	query := url.Values{"org": {cfg.InfluxOrg}, "bucket": {cfg.InfluxBucket}, "precision": {"ns"}}
	return &Repository{
		db:        db,
		endpoint:  strings.TrimRight(cfg.InfluxURL, "/") + "/api/v2/write?" + query.Encode(),
		token:     cfg.InfluxToken,
		tokenFile: cfg.InfluxTokenFile,
		client: http.Client{
			Timeout:       3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

type counts struct {
	ActiveGems  int64 `json:"active_gems"`
	OpenReports int64 `json:"open_reports"`
	Users       int64 `json:"users"`
}

func (r *Repository) counts(ctx context.Context) (counts, error) {
	stats, _, err := postgrest.CollectRaw(ctx, r.db, postgrest.RPC[counts]("nep_metrics").Arguments(map[string]any{}).Value())
	return stats, err
}

func (r *Repository) store(ctx context.Context, events []event) error {
	if r == nil {
		return errors.New("telemetry is not configured")
	}
	var points strings.Builder
	for _, entry := range events {
		fmt.Fprintf(&points, "%s,release=%s,event_id=%s count=1i",
			entry.Name, entry.Release, entry.ID)
		for _, field := range entry.fields() {
			if *field.value != "" {
				fmt.Fprintf(&points, ",%s=%q", field.name, *field.value)
			}
		}
		fmt.Fprintf(&points, " %d\n", entry.OccurredAt.UnixNano())
	}
	return r.write(ctx, points.String())
}

func (r *Repository) write(ctx context.Context, points string) error {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		r.endpoint,
		strings.NewReader(points),
	)
	if err != nil {
		return err
	}
	token := r.token
	// Compose can finish provisioning the write token after the API starts.
	if r.tokenFile != "" {
		data, err := os.ReadFile(r.tokenFile)
		if err != nil {
			return err
		}
		token = strings.TrimSpace(string(data))
		if token == "" {
			return errors.New("telemetry token is empty")
		}
	}
	request.Header.Set("Authorization", "Token "+token)
	request.Header.Set("Content-Type", "text/plain; charset=utf-8")
	response, err := r.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("InfluxDB write status %d", response.StatusCode)
	}
	return nil
}
