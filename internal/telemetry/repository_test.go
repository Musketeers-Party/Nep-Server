package telemetry

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nep-server/internal/app"
	"nep-server/internal/config"
	"nep-server/internal/database"
)

func TestMonitoringSample(t *testing.T) {
	points := make(chan string, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/v1/rpc/nep_metrics":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"active_gems":12,"open_reports":2,"users":31}`)
		case "/api/v2/write":
			body, _ := io.ReadAll(r.Body)
			points <- string(body)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	db, err := database.Open(upstream.URL, "test-only")
	if err != nil {
		t.Fatal(err)
	}
	m := NewModule(&app.Container{DB: db, Logger: slog.Default(), Config: config.Config{
		InfluxURL: upstream.URL, InfluxToken: "write-only",
	}})
	m.Record(200)
	m.Record(503)
	for _, want := range []string{"requests=2i,errors=1i", "requests=0i,errors=0i"} {
		m.sample(t.Context(), time.Minute)
		select {
		case point := <-points:
			if !strings.HasPrefix(point, "server "+want+",uptime=60i,active_gems=12i,open_reports=2i,users=31i") {
				t.Fatalf("unexpected sample: %s", point)
			}
		default:
			t.Fatal("missing server sample")
		}
	}
}

func TestWriteTokenProvisionedAfterStartup(t *testing.T) {
	influx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token write-only" {
			t.Error("unexpected write credential")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer influx.Close()
	path := filepath.Join(t.TempDir(), "token")
	repo := newRepository(config.Config{InfluxURL: influx.URL, InfluxTokenFile: path}, nil)
	events := []event{{Name: "report_recorded.v1"}}
	if err := repo.store(t.Context(), events); err == nil {
		t.Fatal("write succeeded without a token")
	}
	if err := os.WriteFile(path, []byte("write-only\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := repo.store(t.Context(), events); err != nil {
		t.Fatal(err)
	}
}
