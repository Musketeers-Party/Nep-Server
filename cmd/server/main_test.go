package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"nep-server/internal/app"
	"nep-server/internal/config"
	"nep-server/internal/database"
	"nep-server/internal/utils"
)

func TestRoutesAndTelemetry(t *testing.T) {
	const subject = "0ac246ac-28e8-44b0-b666-8fde39499a27"
	const password = "test password"
	var storedHash atomic.Pointer[string]
	supabase := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/v1/nep_readiness":
			fmt.Fprint(w, `{"ready":true}`)
		case "/rest/v1/nep_accounts":
			if r.URL.Query().Get("id") == "eq."+subject && r.URL.Query().Get("select") == "id,username" {
				fmt.Fprintf(w, `[{"id":%q,"username":"pilot-tester"}]`, subject)
				return
			}
			if r.URL.Query().Get("username") != "eq.pilot-tester" {
				fmt.Fprint(w, `[]`)
				return
			}
			if hash := storedHash.Load(); hash != nil {
				fmt.Fprintf(w, `[{"id":%q,"password_hash":%q}]`, subject, *hash)
			} else {
				fmt.Fprint(w, `[]`)
			}
		case "/rest/v1/rpc/nep_create_account":
			var payload struct {
				Username string `json:"p_username"`
				Hash     string `json:"p_hash"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Username != "pilot-tester" ||
				bcrypt.CompareHashAndPassword([]byte(payload.Hash), []byte(password)) != nil {
				t.Error("registration did not send the normalized username and a bcrypt hash")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !storedHash.CompareAndSwap(nil, &payload.Hash) {
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"code":"23505","message":"duplicate username"}`)
				return
			}
			fmt.Fprintf(w, `{"id":%q,"username":"pilot-tester","anonymous":false}`, subject)
		case "/rest/v1/rpc/nep_nearby":
			fmt.Fprint(w, `[]`)
		case "/rest/v1/rpc/nep_post":
			fmt.Fprintf(w, `{"id":%q,"category":"story"}`, subject)
		case "/rest/v1/rpc/nep_rate":
			fmt.Fprint(w, `{"recorded":true}`)
		case "/rest/v1/rpc/nep_report":
			fmt.Fprint(w, `true`)
		case "/rest/v1/rpc/nep_unlock":
			body, _ := io.ReadAll(r.Body)
			if !bytes.Contains(body, []byte(subject)) {
				t.Error("missing verified subject in unlock RPC")
			}
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"code":"P0001","message":"OUT_OF_RANGE","details":null,"hint":null}`)
		default:
			t.Errorf("unexpected Supabase path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer supabase.Close()

	var writes atomic.Int32
	var outage atomic.Bool
	influx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/api/v2/write" || r.Header.Get("Authorization") != "Token write-only" ||
			!strings.Contains(string(raw), "location_permission_result.v1,environment=qa") || strings.Contains(string(raw), subject) {
			t.Error("unexpected telemetry write")
		}
		writes.Add(1)
		if outage.Load() {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(204)
	}))
	defer influx.Close()
	db, err := database.Open(supabase.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	engine, err := endpointLoad(&app.Container{DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: config.Config{SupabaseURL: supabase.URL, AuthSecret: strings.Repeat("x", 32), Environment: "qa",
			InfluxURL: influx.URL, InfluxOrg: "org", InfluxBucket: "bucket", InfluxToken: "write-only"}})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		out := httptest.NewRecorder()
		engine.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s %s: got %d (%s), want %d", method, path, out.Code, out.Body.String(), want)
		}
		var envelope struct {
			Code     utils.Code      `json:"code"`
			Messages string          `json:"messages"`
			Data     json.RawMessage `json:"data"`
		}
		decoder := json.NewDecoder(bytes.NewReader(out.Body.Bytes()))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&envelope); err != nil || envelope.Code == "" || envelope.Messages == "" {
			t.Fatalf("%s %s: invalid response envelope %s (%v)", method, path, out.Body, err)
		}
		if (want < 400) != (envelope.Code == utils.Success) || (want >= 400 && len(envelope.Data) != 0) {
			t.Fatalf("%s %s: unexpected response envelope %s", method, path, out.Body)
		}
		return out
	}
	request("GET", "/healthz", "", "", 200)
	request("GET", "/v1/policy", "", "", 200)
	request("GET", "/v1/unknown", "", "", 404)
	request("GET", "/v1/policy/", "", "", 404)
	request("POST", "/v1/policy", "", "", 405)
	request("POST", "/v1/gems/nearby", `{}`, "", 401)
	request("GET", "/v1/auth/me", "", "", 401)
	request("POST", "/v1/auth/register", `{"username":"pilot-tester","password":"too short"}`, "", 400)
	registration := `{"username":"Pilot-Tester","password":"` + password + `"}`
	created := request("POST", "/v1/auth/register", registration, "", 201)
	if !strings.Contains(created.Body.String(), `"data":{"id":"`+subject+`"`) ||
		strings.Contains(created.Body.String(), "password") {
		t.Fatal("registration did not return a safe profile", created.Body.String())
	}
	duplicate := request("POST", "/v1/auth/register", registration, "", 409)
	if !strings.Contains(duplicate.Body.String(), `"code":"USERNAME_TAKEN"`) {
		t.Fatal("unexpected duplicate registration error", duplicate.Body.String())
	}
	wrong := request("POST", "/v1/auth/login", `{"username":"pilot-tester","password":"incorrect"}`, "", 401)
	unknown := request("POST", "/v1/auth/login", `{"username":"unknown","password":"incorrect"}`, "", 401)
	if wrong.Body.String() != unknown.Body.String() {
		t.Fatal("credential responses disclose account existence")
	}
	login := request("POST", "/v1/auth/login", `{"username":"pilot-tester","password":"test password"}`, "", 200)
	var credentials struct {
		Data struct {
			Token string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &credentials); err != nil || credentials.Data.Token == "" {
		t.Fatalf("missing bearer token: %v", err)
	}
	token := credentials.Data.Token
	me := request("GET", "/v1/auth/me", "", token, 200)
	if !strings.Contains(me.Body.String(), `"data":{"id":"`+subject+`","username":"pilot-tester","anonymous":false}`) {
		t.Fatal("unexpected current user profile", me.Body.String())
	}
	nearby := request("POST", "/v1/gems/nearby", `{"latitude":0,"longitude":0}`, token, 200)
	if !strings.Contains(nearby.Body.String(), `"data":[]`) {
		t.Fatal("expected an empty array inside data", nearby.Body.String())
	}
	request("POST", "/v1/gems", `{"request_id":"`+subject+`","message":"Test","category":"story"}`, token, 201)
	request("POST", "/v1/gems/"+subject+"/rating", `{"choice":"good"}`, token, 200)
	request("POST", "/v1/gems/"+subject+"/reports", `{"reason":"spam"}`, token, 200)
	unlock := request("POST", "/v1/gems/"+subject+"/unlock", `{}`, token, 403)
	if !strings.Contains(unlock.Body.String(), `"code":"OUT_OF_RANGE"`) {
		t.Fatal("unexpected RPC error contract", unlock.Body.String())
	}
	event := fmt.Sprintf(`{"events":[{"event_id":"57bc02be-f533-4e55-9142-ab1688dfe81a","name":"location_permission_result.v1","app_release":"test","outcome":"denied","occurred_at":%q}]}`,
		time.Now().UTC().Format(time.RFC3339Nano))
	collected := request("POST", "/v1/telemetry", event, token, 200)
	if strings.Contains(collected.Body.String(), `"data":`) {
		t.Fatal("telemetry acknowledgement should omit data", collected.Body.String())
	}
	request("POST", "/v1/telemetry", strings.Replace(event, `"outcome":`, `"token":`, 1), token, 400)
	outage.Store(true)
	request("POST", "/v1/telemetry", event, token, 503)
	request("POST", "/v1/gems/nearby", `{"latitude":0,"longitude":0}`, token, 200)
	if writes.Load() != 2 {
		t.Fatalf("expected two writes, got %d", writes.Load())
	}
}
