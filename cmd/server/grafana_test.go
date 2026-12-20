package main

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"nep-server/internal/app"
	"nep-server/internal/config"
	"nep-server/internal/database"
)

func TestOperatorGrafana(t *testing.T) {
	const subject = "0ac246ac-28e8-44b0-b666-8fde39499a27"
	const base = "/operator/grafana/"
	jwks, sign := testSupabaseAuth(t)
	var admin atomic.Bool
	supabase := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/auth/v1/.well-known/jwks.json":
			jwks(w, r)
		case "/rest/v1/rpc/nep_account_role":
			if admin.Load() {
				fmt.Fprint(w, `"admin"`)
			} else {
				fmt.Fprint(w, `"user"`)
			}
		default:
			t.Errorf("unexpected Supabase request: %s", r.URL.Path)
		}
	}))
	defer supabase.Close()
	grafana := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-WEBAUTH-USER") != "nep-"+subject || r.Header.Get("Cookie") != "" ||
			r.Header.Get("Authorization") != "" || !strings.HasPrefix(r.URL.Path, base) {
			t.Error("Grafana must receive only the verified viewer identity")
		}
		w.Header().Set("Set-Cookie", "grafana_session=private")
		fmt.Fprint(w, "dashboard")
	}))
	defer grafana.Close()
	db, err := database.Open(supabase.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	engine, err := endpointLoad(t.Context(), &app.Container{DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: config.Config{SupabaseURL: supabase.URL, GrafanaURL: grafana.URL}})
	if err != nil {
		t.Fatal(err)
	}
	token := sign(supabase.URL, subject)
	var cookie *http.Cookie
	call := func(method, path, origin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://nep.test"+path, nil)
		req.Header.Set("X-WEBAUTH-USER", "admin")
		req.Header.Set("Origin", origin)
		req.Header.Set("Authorization", "Bearer "+token)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		out := httptest.NewRecorder()
		engine.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, out.Code, want)
		}
		return out
	}
	call("POST", base+"session", "", 404)
	admin.Store(true)
	call("GET", base, "", 404)
	open := call("POST", base+"session", "", 204)
	cookie = open.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode ||
		cookie.Path != base || cookie.Value == token || cookie.MaxAge <= 0 || cookie.MaxAge > 1800 {
		t.Fatal("expected a short-lived, opaque, scoped cookie")
	}
	page := call("GET", base, "", 200)
	if page.Body.String() != "dashboard" || page.Header().Get("Set-Cookie") != "" || page.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unexpected proxy response")
	}
	call("POST", base+"api/ds/query", "https://nep.test", 200)
	call("POST", base+"api/ds/query", "https://other.test", 403)
	call("POST", base+"api/admin/users", "", 404)
	call("DELETE", base+"session", "", 204)
	call("GET", base, "", 404)
	cookie = call("POST", base+"session", "", 204).Result().Cookies()[0]
	admin.Store(false)
	call("GET", base+"api/dashboards/home", "", 404)
}
