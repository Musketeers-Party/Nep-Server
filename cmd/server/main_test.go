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

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"nep-server/internal/app"
	"nep-server/internal/config"
	"nep-server/internal/database"
	"nep-server/internal/utils"
)

func TestRoutesAndTelemetry(t *testing.T) {
	const subject = "0ac246ac-28e8-44b0-b666-8fde39499a27"
	const email = "pilot+tester@example.com"
	jwks, sign := testSupabaseAuth(t)
	var lastPostID atomic.Pointer[uuid.UUID]
	var role atomic.Value
	role.Store("user")
	supabase := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/v1/nep_readiness":
			fmt.Fprint(w, `{"ready":true}`)
		case "/auth/v1/.well-known/jwks.json":
			jwks(w, r)
		case "/rest/v1/rpc/nep_account_role":
			var args map[string]string
			_ = json.NewDecoder(r.Body).Decode(&args)
			if args["p_id"] != subject {
				fmt.Fprint(w, "null")
				return
			}
			fmt.Fprintf(w, "%q", role.Load())
		case "/rest/v1/rpc/nep_user_profile":
			fmt.Fprintf(w, `{"id":%q,"username":"pilot-tester","email":%q}`, subject, email)
		case "/rest/v1/rpc/nep_nearby":
			fmt.Fprint(w, `[]`)
		case "/rest/v1/rpc/nep_post":
			var args struct {
				RequestID uuid.UUID  `json:"p_request"`
				Author    string     `json:"p_user"`
				ExpiresAt *time.Time `json:"p_expires_at"`
			}
			if err := json.NewDecoder(r.Body).Decode(&args); err != nil || args.RequestID == uuid.Nil ||
				args.Author != subject {
				t.Error("nep_post requires a valid request ID and verified author")
				w.WriteHeader(400)
				return
			}
			lastPostID.Store(&args.RequestID)
			if args.ExpiresAt != nil {
				if args.ExpiresAt.After(time.Now().Add(30 * 24 * time.Hour)) {
					w.WriteHeader(400)
					fmt.Fprint(w, `{"code":"P0001","message":"INVALID_EXPIRY"}`)
					return
				}
				fmt.Fprintf(w, `{"id":%q,"category":"story","expires_at":%q}`, subject, args.ExpiresAt.Format(time.RFC3339))
				return
			}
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
		Config: config.Config{SupabaseURL: supabase.URL, Environment: "qa",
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
		if want == http.StatusNoContent || want == http.StatusNotFound {
			if out.Body.Len() != 0 {
				t.Fatalf("%s %s: expected an empty body, got %s", method, path, out.Body)
			}
			if want == http.StatusNotFound &&
				(out.Header().Get("WWW-Authenticate") != "" || out.Header().Get("Allow") != "") {
				t.Fatalf("%s %s: 404 revealed authentication or allowed methods", method, path)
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
	request("GET", "/healthz", "", "", 200)
	request("GET", "/v1/policy", "", "", 200)
	request("GET", "/v1/unknown", "", "", 404)
	request("GET", "/v1/policy/", "", "", 404)
	request("POST", "/v1/policy", "", "", 404)
	request("POST", "/v1/gems/nearby", `{}`, "", 401)
	request("GET", "/v1/auth/me", "", "", 404)
	request("GET", "/v1/users/me", "", "", 401)
	request("POST", "/v1/auth/register", `{}`, "", 404)
	request("POST", "/v1/auth/login", `{}`, "", 404)
	request("PATCH", "/v1/auth/password", `{}`, "", 404)
	token := sign(supabase.URL, subject)
	request("GET", "/v1/users/me", "", sign(supabase.URL, uuid.NewString()), 401)
	request("GET", "/v1/admin-test", "", "", 404)
	request("GET", "/v1/admin-test", "", "invalid-token", 404)
	request("GET", "/v1/admin-test", "", token, 404)
	request("POST", "/v1/admin-test", "", "", 404)
	role.Store("admin")
	request("GET", "/v1/admin-test", "", token, http.StatusNoContent)
	role.Store("user")
	request("GET", "/v1/admin-test", "", token, 404)
	me := request("GET", "/v1/users/me", "", token, 200)
	if !strings.Contains(me.Body.String(), `"data":{"id":"`+subject+`","username":"pilot-tester","email":"`+email+`","anonymous":false}`) ||
		strings.Contains(me.Body.String(), `"role"`) {
		t.Fatal("unexpected current user profile", me.Body.String())
	}
	nearby := request("POST", "/v1/gems/nearby", `{"latitude":0,"longitude":0}`, token, 200)
	if !strings.Contains(nearby.Body.String(), `"data":[]`) {
		t.Fatal("expected an empty array inside data", nearby.Body.String())
	}
	gemBody := `{"message":"Test","category":"story","fix":{"latitude":0,"longitude":0,"accuracy_m":5,"captured_at":%q}}`
	invalidFix := request("POST", "/v1/gems", fmt.Sprintf(gemBody, "12/12/10"), token, 400)
	if !strings.Contains(invalidFix.Body.String(), "Invalid date-time; use RFC 3339") {
		t.Fatal("expected an RFC 3339 validation message", invalidFix.Body.String())
	}
	body := fmt.Sprintf(gemBody, time.Now().UTC().Format(time.RFC3339))
	post := func(payload string) uuid.UUID {
		t.Helper()
		created := request("POST", "/v1/gems", payload, token, 201)
		var result struct {
			Data struct {
				RequestID uuid.UUID `json:"request_id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil || result.Data.RequestID == uuid.Nil ||
			result.Data.RequestID != *lastPostID.Load() {
			t.Fatalf("expected the stored request ID in the create response, got %s", created.Body)
		}
		return result.Data.RequestID
	}
	firstID := post(body)
	if post(body) == firstID {
		t.Fatal("requests with no ID must receive distinct IDs")
	}
	if post(`{"request_id":"`+subject+`",`+body[1:]).String() != subject {
		t.Fatal("client-supplied request ID was not preserved")
	}
	expiry := time.Now().UTC().Add(7 * 24 * time.Hour).Format(time.RFC3339)
	withExpiry := request("POST", "/v1/gems", fmt.Sprintf(`{"expires_at":%q,`, expiry)+body[1:], token, 201)
	if !strings.Contains(withExpiry.Body.String(), `"expires_at":"`+expiry+`"`) {
		t.Fatal("custom expiry was not returned", withExpiry.Body.String())
	}
	badExpiry := time.Now().UTC().Add(31 * 24 * time.Hour).Format(time.RFC3339)
	out := request("POST", "/v1/gems", fmt.Sprintf(`{"expires_at":%q,`, badExpiry)+body[1:], token, 400)
	if !strings.Contains(out.Body.String(), `"code":"INVALID_EXPIRY"`) {
		t.Fatal("unexpected expiry error", out.Body.String())
	}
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
