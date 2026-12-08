package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"nep-server/internal/app"
	"nep-server/internal/config"
	"nep-server/internal/database"
	"nep-server/internal/utils"
)

func TestRoutesAndTelemetry(t *testing.T) {
	const subject = "0ac246ac-28e8-44b0-b666-8fde39499a27"
	const password = "a+b123"
	const newPassword = "new+pass"
	const email = "pilot+tester@example.com"
	var storedHash atomic.Pointer[string]
	var role atomic.Value
	role.Store("user")
	supabase := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/v1/nep_readiness":
			fmt.Fprint(w, `{"ready":true}`)
		case "/rest/v1/nep_accounts":
			if r.URL.Query().Get("id") == "eq."+subject && r.URL.Query().Get("select") == "role" {
				fmt.Fprintf(w, `[{"role":%q}]`, role.Load())
				return
			}
			if r.URL.Query().Get("username") != "eq.pilot-tester" && r.URL.Query().Get("email") != "eq."+email &&
				r.URL.Query().Get("id") != "eq."+subject {
				fmt.Fprint(w, `[]`)
				return
			}
			if hash := storedHash.Load(); hash != nil {
				fmt.Fprintf(w, `[{"id":%q,"password_hash":%q}]`, subject, *hash)
			} else {
				fmt.Fprint(w, `[]`)
			}
		case "/rest/v1/rpc/nep_user_profile":
			fmt.Fprintf(w, `{"id":%q,"username":"pilot-tester","email":%q}`, subject, email)
		case "/rest/v1/rpc/nep_change_password":
			var input struct {
				ID          string `json:"p_id"`
				CurrentHash string `json:"p_current_hash"`
				NewHash     string `json:"p_new_hash"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.ID != subject ||
				bcrypt.CompareHashAndPassword([]byte(input.NewHash), []byte(newPassword)) != nil {
				t.Error("password change did not send the verified subject and new bcrypt hash")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			current := storedHash.Load()
			changed := current != nil && *current == input.CurrentHash && storedHash.CompareAndSwap(current, &input.NewHash)
			fmt.Fprint(w, changed)
		case "/rest/v1/rpc/nep_register_account":
			var payload struct {
				Username string `json:"p_username"`
				Email    string `json:"p_email"`
				Hash     string `json:"p_hash"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Email != email ||
				bcrypt.CompareHashAndPassword([]byte(payload.Hash), []byte(password)) != nil {
				t.Error("registration did not send a normalized email and a bcrypt hash")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !storedHash.CompareAndSwap(nil, &payload.Hash) {
				w.WriteHeader(http.StatusBadRequest)
				code := "EMAIL_TAKEN"
				if payload.Username == "pilot-tester" {
					code = "USERNAME_TAKEN"
				}
				fmt.Fprintf(w, `{"code":"P0001","message":%q}`, code)
				return
			}
			if payload.Username != "pilot-tester" {
				t.Error("registration did not normalize the username")
			}
			fmt.Fprintf(w, `{"id":%q,"username":"pilot-tester","email":%q,"anonymous":false}`, subject, email)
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
	engine.GET("/v1/admin-test", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	send := func(method, path, body, token, contentType string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		out := httptest.NewRecorder()
		engine.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s %s: got %d (%s), want %d", method, path, out.Code, out.Body.String(), want)
		}
		if want == http.StatusNoContent {
			if out.Body.Len() != 0 {
				t.Fatalf("%s %s: expected an empty body, got %s", method, path, out.Body)
			}
			return out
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
	request := func(method, path, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		return send(method, path, body, token, "application/json", want)
	}
	form := func(path string, fields url.Values, want int) *httptest.ResponseRecorder {
		t.Helper()
		return send("POST", path, fields.Encode(), "", "application/x-www-form-urlencoded", want)
	}
	request("GET", "/healthz", "", "", 200)
	request("GET", "/v1/policy", "", "", 200)
	request("GET", "/v1/unknown", "", "", 404)
	request("GET", "/v1/policy/", "", "", 404)
	request("POST", "/v1/policy", "", "", 405)
	request("POST", "/v1/gems/nearby", `{}`, "", 401)
	request("GET", "/v1/auth/me", "", "", 404)
	request("GET", "/v1/users/me", "", "", 401)
	request("POST", "/v1/auth/register", `{"username":"pilot-tester","password":"short"}`, "", 400)
	registration := url.Values{"username": {"Pilot-Tester"}, "email": {strings.ToUpper(email)}, "password": {password}}
	created := form("/v1/auth/register", registration, 201)
	if !strings.Contains(created.Body.String(), `"data":{"id":"`+subject+`"`) ||
		strings.Contains(created.Body.String(), "password") {
		t.Fatal("registration did not return a safe profile", created.Body.String())
	}
	duplicate := form("/v1/auth/register", registration, 409)
	if !strings.Contains(duplicate.Body.String(), `"code":"USERNAME_TAKEN"`) {
		t.Fatal("unexpected duplicate registration error", duplicate.Body.String())
	}
	registration.Del("username")
	duplicateEmail := form("/v1/auth/register", registration, 409)
	if !strings.Contains(duplicateEmail.Body.String(), `"code":"EMAIL_TAKEN"`) {
		t.Fatal("unexpected duplicate email error", duplicateEmail.Body.String())
	}
	form("/v1/auth/register", url.Values{"email": {"bad@"}, "password": {password}}, 400)
	wrong := request("POST", "/v1/auth/login", `{"username":"pilot-tester","password":"incorrect"}`, "", 401)
	unknown := request("POST", "/v1/auth/login", `{"username":"unknown","password":"incorrect"}`, "", 401)
	if wrong.Body.String() != unknown.Body.String() {
		t.Fatal("credential responses disclose account existence")
	}
	request("POST", "/v1/auth/login", `{"username":"pilot-tester","password":"`+password+`"}`, "", 200)
	send("POST", "/v1/auth/login?identifier=pilot-tester", `password=test+password`, "", "application/x-www-form-urlencoded", 400)
	login := form("/v1/auth/login", url.Values{"identifier": {strings.ToUpper(email)}, "password": {password}}, 200)
	var credentials struct {
		Data struct {
			Token string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &credentials); err != nil || credentials.Data.Token == "" {
		t.Fatalf("missing bearer token: %v", err)
	}
	token := credentials.Data.Token
	request("GET", "/v1/admin-test", "", "", 401)
	request("GET", "/v1/admin-test", "", token, 403)
	role.Store("admin")
	request("GET", "/v1/admin-test", "", token, http.StatusNoContent)
	role.Store("user")
	request("GET", "/v1/admin-test", "", token, 403)
	request("PATCH", "/v1/auth/password", `{}`, "", 401)
	wrongPassword := request("PATCH", "/v1/auth/password", `{"current_password":"incorrect","new_password":"new+pass"}`, token, 403)
	if !strings.Contains(wrongPassword.Body.String(), `"code":"INVALID_CURRENT_PASSWORD"`) {
		t.Fatal("unexpected password change error", wrongPassword.Body.String())
	}
	request("PATCH", "/v1/auth/password", `{"current_password":"`+password+`","new_password":"short"}`, token, 400)
	send("PATCH", "/v1/auth/password", url.Values{
		"current_password": {password}, "new_password": {newPassword},
	}.Encode(), token, "application/x-www-form-urlencoded", 200)
	form("/v1/auth/login", url.Values{"identifier": {email}, "password": {password}}, 401)
	form("/v1/auth/login", url.Values{"identifier": {email}, "password": {newPassword}}, 200)
	me := request("GET", "/v1/users/me", "", token, 200)
	if !strings.Contains(me.Body.String(), `"data":{"id":"`+subject+`","username":"pilot-tester","email":"`+email+`","anonymous":false,"role":"user"}`) {
		t.Fatal("unexpected current user profile", me.Body.String())
	}
	nearby := request("POST", "/v1/gems/nearby", `{"latitude":0,"longitude":0}`, token, 200)
	if !strings.Contains(nearby.Body.String(), `"data":[]`) {
		t.Fatal("expected an empty array inside data", nearby.Body.String())
	}
	gemBody := `{"request_id":%q,"message":"Test","category":"story","fix":{"latitude":0,"longitude":0,"accuracy_m":5,"captured_at":%q}}`
	invalidFix := request("POST", "/v1/gems", fmt.Sprintf(gemBody, subject, "12/12/10"), token, 400)
	if !strings.Contains(invalidFix.Body.String(), "Invalid date-time; use RFC 3339") {
		t.Fatal("expected an RFC 3339 validation message", invalidFix.Body.String())
	}
	request("POST", "/v1/gems", fmt.Sprintf(gemBody, subject, time.Now().UTC().Format(time.RFC3339)), token, 201)
	request("POST", "/v1/gems/"+subject+"/rating", `{"choice":"good"}`, token, 200)
	request("POST", "/v1/gems/"+subject+"/reports", `{"reason":"spam"}`, token, 200)
	unlock := request("POST", "/v1/gems/"+subject+"/unlock", `{}`, token, 403)
	if !strings.Contains(unlock.Body.String(), `"code":"OUT_OF_RANGE"`) {
		t.Fatal("unexpected RPC error contract", unlock.Body.String())
	}
	event := fmt.Sprintf(`{"events":[{"event_id":"57bc02be-f533-4e55-9142-ab1688dfe81a","name":"location_permission_result.v1","app_release":"test","outcome":"denied","occurred_at":%q}]}`,
		time.Now().UTC().Format(time.RFC3339Nano))
	request("POST", "/v1/telemetry", event, token, http.StatusNoContent)
	request("POST", "/v1/telemetry", strings.Replace(event, `"outcome":`, `"token":`, 1), token, 400)
	outage.Store(true)
	request("POST", "/v1/telemetry", event, token, 503)
	request("POST", "/v1/gems/nearby", `{"latitude":0,"longitude":0}`, token, 200)
	if writes.Load() != 2 {
		t.Fatalf("expected two writes, got %d", writes.Load())
	}
}
