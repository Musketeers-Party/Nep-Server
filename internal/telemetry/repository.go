package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Repository struct {
	endpoint    string
	token       string
	environment string
	client      http.Client
}

func newRepository(baseURL, org, bucket, token, environment string) *Repository {
	if baseURL == "" {
		return nil
	}
	query := url.Values{"org": {org}, "bucket": {bucket}, "precision": {"ns"}}
	return &Repository{
		endpoint: strings.TrimRight(baseURL, "/") + "/api/v2/write?" + query.Encode(),
		token:    token, environment: environment,
		client: http.Client{
			Timeout:       3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (r *Repository) store(ctx context.Context, events []event) error {
	if r == nil {
		return errors.New("telemetry is not configured")
	}
	var points strings.Builder
	for _, entry := range events {
		fmt.Fprintf(&points, "%s,environment=%s,release=%s,event_id=%s count=1i",
			entry.Name, r.environment, entry.Release, entry.ID)
		for _, field := range entry.fields() {
			if *field.value != "" {
				fmt.Fprintf(&points, ",%s=%q", field.name, *field.value)
			}
		}
		fmt.Fprintf(&points, " %d\n", entry.OccurredAt.UnixNano())
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		r.endpoint,
		strings.NewReader(points.String()),
	)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Token "+r.token)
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
