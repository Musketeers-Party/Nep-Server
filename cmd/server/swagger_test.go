package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nep-server/internal/app"
)

func TestSwaggerDocumentsRegisteredRoutes(t *testing.T) {
	engine, err := endpointLoad(t.Context(), &app.Container{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	ui := httptest.NewRecorder()
	engine.ServeHTTP(ui, httptest.NewRequest(http.MethodGet, "/docs/index.html", nil))
	if ui.Code != http.StatusOK || !strings.Contains(ui.Body.String(), "Swagger UI") {
		t.Fatalf("Swagger UI unavailable: status %d", ui.Code)
	}
	raw := httptest.NewRecorder()
	engine.ServeHTTP(raw, httptest.NewRequest(http.MethodGet, "/docs/doc.json", nil))
	if raw.Code != http.StatusOK {
		t.Fatalf("Swagger JSON unavailable: status %d", raw.Code)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			Security []map[string][]string `json:"security"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	for _, route := range engine.Routes() {
		if strings.HasPrefix(route.Path, "/v1/admin/") {
			if _, ok := spec.Paths[strings.ReplaceAll(route.Path, ":id", "{id}")]; ok {
				t.Errorf("operator route %s must not appear in public Swagger", route.Path)
			}
			continue
		}
		if strings.HasPrefix(route.Path, "/docs/") || strings.HasPrefix(route.Path, "/operator") {
			continue
		}
		path := strings.ReplaceAll(route.Path, ":id", "{id}")
		operation, ok := spec.Paths[path][strings.ToLower(route.Method)]
		if !ok {
			t.Errorf("missing Swagger operation for %s %s", route.Method, path)
			continue
		}
		protected := strings.HasPrefix(path, "/v1/gems") ||
			path == "/v1/users/me" || strings.HasPrefix(path, "/v1/users/me/") ||
			path == "/v1/telemetry" || path == "/v1/pass" || path == "/v1/pass/checkout"
		bearer := false
		for _, requirement := range operation.Security {
			if _, ok := requirement["BearerAuth"]; ok {
				bearer = true
			}
		}
		if protected != bearer {
			t.Errorf("unexpected BearerAuth requirement for %s %s", route.Method, path)
		}
	}
}
