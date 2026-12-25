package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"
	"github.com/gin-gonic/gin"

	"nep-server/internal/config"
	"nep-server/pkg/core"
)

type eventRecorder struct {
	*sentry.HTTPSyncTransport
	events []*sentry.Event
}

func (r *eventRecorder) SendEvent(event *sentry.Event) {
	r.events = append(r.events, event)
}

func TestSentryRequests(t *testing.T) {
	options := sentryOptions(config.Config{SentryDSN: "https://public@example.invalid/1", SentryEnvironment: "development"})
	if rate := sentryOptions(config.Config{SentryEnvironment: "production"}).TracesSampleRate; rate != 0.1 {
		t.Fatalf("production sample rate = %v", rate)
	}
	recorder := &eventRecorder{HTTPSyncTransport: sentry.NewHTTPSyncTransport()}
	options.Transport = recorder
	client, err := sentry.NewClient(options)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(sentry.SetHubOnContext(c.Request.Context(), sentry.NewHub(client, sentry.NewScope())))
	})
	registerRecovery(router, core.NewBaseHandler(slog.New(slog.NewTextHandler(io.Discard, nil))), true)
	router.POST("/items/:id", func(c *gin.Context) {
		_, _ = io.ReadAll(c.Request.Body)
		switch c.Param("id") {
		case "private-panic":
			panic("private panic value")
		case "private-error":
			c.Status(503)
		default:
			c.Status(400)
		}
	})
	for _, tc := range []struct {
		path          string
		status, count int
	}{
		{"private-panic", 500, 2},
		{"private-error", 503, 2},
		{"private-invalid", 400, 1},
	} {
		recorder.events = nil
		req := httptest.NewRequest("POST", "/items/"+tc.path+"?location=private", strings.NewReader("private body"))
		req.Header.Set("Authorization", "Bearer private")
		req.Header.Set("X-Other", "private")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		events := recorder.events
		if w.Code != tc.status || len(events) != tc.count {
			t.Fatalf("%s: HTTP %d, %d events", tc.path, w.Code, len(events))
		}
		if tc.status == 500 && (!strings.Contains(w.Body.String(), "Internal server error") ||
			len(events[0].Exception) == 0 || events[0].Exception[0].Stacktrace == nil) {
			t.Fatal("lost panic response or stack")
		}
		if transaction := events[len(events)-1]; transaction.Type != "transaction" || transaction.Transaction != "POST /items/:id" {
			t.Fatalf("unexpected transaction %q", transaction.Transaction)
		}
		data, err := json.Marshal(events)
		if err != nil || strings.Contains(string(data), "private") {
			t.Fatal("event not serializable or contains sensitive data")
		}
	}
}
