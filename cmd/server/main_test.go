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

	"github.com/google/uuid"
	"nep-server/internal/app"
	"nep-server/internal/config"
	"nep-server/internal/database"
	"nep-server/internal/utils"
)

func TestRoutesAndTelemetry(t *testing.T) {
	const subject = "0ac246ac-28e8-44b0-b666-8fde39499a27"
	const targetUser = "9bf4ee47-b342-411a-92ac-fd28a679f62d"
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
		case "/rest/v1/rpc/nep_admin":
			var args struct {
				Actor  string `json:"p_actor"`
				Action string `json:"p_action"`
				Target string `json:"p_target"`
				Data   struct {
					Restricted *bool `json:"restricted"`
				} `json:"p_data"`
			}
			if err := json.NewDecoder(r.Body).Decode(&args); err != nil || args.Actor != subject || role.Load() != "admin" {
				t.Error("admin RPC called without a verified operator")
				w.WriteHeader(400)
				return
			}
			switch args.Action {
			case "list_users", "list_gems", "list_reports":
				fmt.Fprint(w, `[]`)
			case "create_gem":
				fmt.Fprintf(w, `{"id":%q}`, subject)
			case "set_user_access":
				if args.Target != targetUser || args.Data.Restricted == nil || !*args.Data.Restricted {
					t.Error("admin RPC did not receive the access change")
				}
				fmt.Fprintf(w, `{"id":%q}`, targetUser)
			default:
				if args.Target != subject {
					t.Error("admin RPC did not receive the target")
				}
				fmt.Fprintf(w, `{"id":%q}`, subject)
			}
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
			!strings.HasPrefix(string(raw), "location_permission_result.v1,release=test,event_id=") || strings.Contains(string(raw), subject) {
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
	engine, err := endpointLoad(t.Context(), &app.Container{DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: config.Config{SupabaseURL: supabase.URL, SupabaseKey: "test-key", SupabasePublishableKey: "sb_publishable_test",
			InfluxURL: influx.URL, InfluxOrg: "org", InfluxBucket: "bucket", InfluxToken: "write-only"}})
	if err != nil {
		t.Fatal(err)
	}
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
	unknown := request("GET", "/no-such-route", "", "", 404)
	concealed := request("GET", "/v1/admin/reports", "", "", 404)
	if concealed.Header().Get("Cache-Control") != unknown.Header().Get("Cache-Control") {
		t.Fatal("admin-only route can be distinguished from an unknown route")
	}
	request("GET", "/v1/admin/reports", "", "invalid-token", 404)
	request("GET", "/v1/admin/reports", "", token, 404)
	request("POST", "/v1/admin/reports", "", "", 404)
	request("PATCH", "/v1/admin/users/"+targetUser, `{"restricted":true}`, token, 404)
	role.Store("admin")
	request("GET", "/v1/admin/monitoring", "", token, 404)
	request("GET", "/v1/admin/monitoring/telemetry", "", token, 404)
	admin := request("GET", "/v1/admin/reports", "", token, 200)
	if !strings.Contains(admin.Body.String(), `"data":[]`) || admin.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected admin response: %s", admin.Body)
	}
	for _, resource := range []string{"gems", "reports", "users"} {
		request("GET", "/v1/admin/"+resource+"?offset=50", "", token, 200)
	}
	request("GET", "/v1/admin/users?offset=-1", "", token, 400)
	gemInput := `{"category":"story","message":"Operator seed","latitude":10.2,"longitude":106.2}`
	request("POST", "/v1/admin/gems", gemInput, token, 201)
	request("PUT", "/v1/admin/gems/"+subject, gemInput, token, 200)
	request("DELETE", "/v1/admin/gems/"+subject, "", token, 200)
	request("PATCH", "/v1/admin/reports/"+subject, `{"resolved":false}`, token, 200)
	request("PATCH", "/v1/admin/users/"+targetUser, `{"role":"admin"}`, token, 400)
	request("PATCH", "/v1/admin/users/"+targetUser, `{"restricted":true}`, token, 200)
	role.Store("user")
	request("GET", "/v1/admin/reports", "", token, 404)
	console := httptest.NewRecorder()
	engine.ServeHTTP(console, httptest.NewRequest("GET", "/operator", nil))
	if console.Code != 200 || !strings.Contains(console.Body.String(), "Operator console") ||
		!strings.Contains(console.Body.String(), `data-view="reports" aria-pressed="true"`) ||
		strings.Contains(console.Body.String(), "monitoring") ||
		!strings.Contains(console.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
		!strings.Contains(console.Header().Get("Content-Security-Policy"), "connect-src 'self' "+supabase.URL+";") {
		t.Fatalf("operator shell unavailable or missing CSP: %d", console.Code)
	}
	authConfig := request("GET", "/operator/auth-config", "", "", 200)
	if strings.Contains(authConfig.Body.String(), "test-key") || !strings.Contains(authConfig.Body.String(), "sb_publishable_test") {
		t.Fatal("operator auth config must expose only browser credentials")
	}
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
