package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nep-server/internal/app"
	"nep-server/internal/config"
	"nep-server/internal/database"
)

func TestPassAccess(t *testing.T) {
	const user = "0ac246ac-28e8-44b0-b666-8fde39499a27"
	const retryKey = "912cbdd5-e31e-4a04-8648-d5688b73cfc7"
	const pass = `{"plan":"free","can_upload_picture":false,"daily_gem_limit":10,"gems_posted_today":10,"resets_at":"2026-12-19T00:00:00Z"}`
	jwks, sign := testSupabaseAuth(t)
	var pro atomic.Bool
	var applied atomic.Int32
	var stored atomic.Pointer[[]byte]
	var objectKey, uploadedKey atomic.Pointer[string]
	var puts, deletes, reads atomic.Int32
	var denied, unavailable, rejectSave atomic.Bool
	const bucketPath = "/storage/v1/s3/gem-images/"
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.URL.Path, bucketPath)
		if !ok || !strings.HasPrefix(key, user+"/") || !strings.HasSuffix(key, ".png") ||
			!strings.Contains(r.Header.Get("Authorization"), "Credential=test-access/") {
			t.Error("expected signed request for a private Gem picture")
		}
		switch r.Method {
		case "PUT":
			puts.Add(1)
			if unavailable.Load() {
				w.WriteHeader(403)
				return
			}
			data, err := io.ReadAll(r.Body)
			if err != nil || r.Header.Get("Content-Type") != "image/png" || r.Header.Get("Cache-Control") != "private, no-store" {
				t.Error("invalid S3 upload")
			}
			if _, err := png.Decode(bytes.NewReader(data)); err != nil {
				t.Error("expected a PNG in storage")
			}
			uploadedKey.Store(&key)
			stored.Store(&data)
		case "GET":
			reads.Add(1)
			if current := objectKey.Load(); current == nil || *current != key {
				t.Error("read a different object than the authorized Gem picture")
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(*stored.Load())
		case "DELETE":
			if current := objectKey.Load(); current != nil && *current == key {
				t.Error("deleted current picture")
			}
			deletes.Add(1)
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected S3 method: %s", r.Method)
		}
	}))
	defer storage.Close()
	db := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/auth/v1/.well-known/jwks.json":
			jwks(w, r)
		case "/rest/v1/rpc/nep_account_role":
			fmt.Fprint(w, `"user"`)
		case "/rest/v1/rpc/nep_pass_status":
			var args map[string]string
			if err := json.NewDecoder(r.Body).Decode(&args); err != nil || args["p_id"] != user {
				t.Error("pass check requires verified subject")
			}
			if pro.Load() {
				fmt.Fprint(w, `{"plan":"pro","can_upload_picture":true,"daily_gem_limit":null}`)
			} else {
				fmt.Fprint(w, pass)
			}
		case "/rest/v1/rpc/nep_user_profile":
			fmt.Fprintf(w, `{"id":%q,"pass":%s}`, user, pass)
		case "/rest/v1/rpc/nep_post":
			w.WriteHeader(400)
			fmt.Fprint(w, `{"code":"P0001","message":"DAILY_GEM_LIMIT"}`)
		case "/rest/v1/rpc/nep_check_gem_image_upload":
			if denied.Load() {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"code":"P0001","message":"GEM_UNAVAILABLE"}`)
				return
			}
			fmt.Fprint(w, `true`)
		case "/rest/v1/rpc/nep_set_gem_image":
			var args struct {
				Owner string          `json:"p_user"`
				Gem   string          `json:"p_id"`
				Type  string          `json:"p_content_type"`
				Key   string          `json:"p_key"`
				Data  json.RawMessage `json:"p_data"`
			}
			if err := json.NewDecoder(r.Body).Decode(&args); err != nil || args.Owner != user || args.Gem != user ||
				args.Type != "image/png" || !pro.Load() || args.Data != nil || uploadedKey.Load() == nil || args.Key != *uploadedKey.Load() {
				t.Error("only the uploaded object key and metadata should reach Postgres")
			}
			if rejectSave.Load() {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"code":"P0001","message":"PRO_PASS_REQUIRED"}`)
				return
			}
			previous := objectKey.Swap(&args.Key)
			_ = json.NewEncoder(w).Encode(map[string]any{"previous_key": previous})
		case "/rest/v1/rpc/nep_get_gem_image":
			if denied.Load() {
				fmt.Fprint(w, `null`)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"content_type": "image/png", "object_key": objectKey.Load()})
		case "/rest/v1/rpc/nep_apply_pro_payment":
			var args map[string]string
			if err := json.NewDecoder(r.Body).Decode(&args); err != nil || args["p_user"] != user || args["p_session"] != "demo:"+user+":"+retryKey {
				t.Error("demo payment must use the verified account and an account-scoped retry key")
			}
			applied.Add(1)
			pro.Store(true)
			fmt.Fprint(w, `true`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer db.Close()
	client, err := database.Open(db.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	engine, err := endpointLoad(&app.Container{
		DB: client, Config: config.Config{SupabaseURL: db.URL, Environment: "qa", AvatarS3: config.AvatarS3{
			Endpoint: storage.URL + "/storage/v1/s3", Region: "us-east-1", AccessKeyID: "test-access", SecretAccessKey: "test-secret",
		}}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	token := sign(db.URL, user)
	call := func(method, path, credentials, body string, status int, want string) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if credentials != "" {
			req.Header.Set("Authorization", "Bearer "+credentials)
		}
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		if res.Code != status || !strings.Contains(res.Body.String(), want) {
			t.Errorf("%s %s: got %d %s; want %d %q", method, path, res.Code, res.Body, status, want)
		}
	}
	call("GET", "/v1/pass", "", "", 401, "UNAUTHORIZED")
	call("GET", "/v1/pass", token, "", 200, `"daily_gem_limit":10`)
	call("GET", "/v1/users/me", token, "", 200, `"pass":{"plan":"free"`)
	call("POST", "/v1/gems", token, `{"category":"story","message":"Gem","fix":{}}`, 429, "DAILY_GEM_LIMIT")
	path := "/v1/gems/" + user + "/image"
	call("PUT", path, "", "", 401, "UNAUTHORIZED")
	call("PUT", path, token, "", 403, "PRO_PASS_REQUIRED")
	call("POST", "/v1/pass/checkout", "", "", 401, "UNAUTHORIZED")
	checkout := func(ctx context.Context, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, "POST", "/v1/pass/checkout", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", key)
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		return res
	}
	if got := checkout(t.Context(), "bogus"); got.Code != 400 {
		t.Fatalf("invalid retry key: %d %s", got.Code, got.Body)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	checkout(ctx, retryKey)
	if applied.Load() != 0 {
		t.Fatal("cancelled checkout granted a pass")
	}
	started := time.Now()
	result := checkout(t.Context(), retryKey)
	if time.Since(started) < 5*time.Second || result.Code != 200 || !strings.Contains(result.Body.String(), `"plan":"pro"`) || applied.Load() != 1 {
		t.Fatalf("expected a 5-second demo checkout returning Pro status, got %d %s after %s", result.Code, result.Body, time.Since(started))
	}
	call("PUT", path, token, "", 400, "INVALID_INPUT")
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("image", "pic.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteTo(part); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	upload := func(want int) {
		t.Helper()
		req := httptest.NewRequest("PUT", path, bytes.NewReader(body.Bytes()))
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		if res.Code != want || (want == 204 && res.Body.Len() != 0) {
			t.Fatalf("upload: %d %s, want %d", res.Code, res.Body, want)
		}
	}
	denied.Store(true)
	upload(404)
	call("GET", path, token, "", 404, "GEM_UNAVAILABLE")
	if puts.Load() != 0 || reads.Load() != 0 {
		t.Fatal("unauthorized requests reached S3")
	}
	denied.Store(false)
	unavailable.Store(true)
	upload(503)
	unavailable.Store(false)
	upload(204)
	upload(204)
	rejectSave.Store(true)
	upload(403)
	if deletes.Load() != 2 {
		t.Fatal("expected cleanup of replaced and rejected objects")
	}
	download := httptest.NewRequest("GET", path, nil)
	download.Header.Set("Authorization", "Bearer "+token)
	downloaded := httptest.NewRecorder()
	engine.ServeHTTP(downloaded, download)
	if downloaded.Code != 200 || reads.Load() != 1 || downloaded.Header().Get("Content-Type") != "image/png" || downloaded.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("download: %d %v", downloaded.Code, downloaded.Header())
	}
	if _, err := png.Decode(downloaded.Body); err != nil {
		t.Fatalf("downloaded picture: %v", err)
	}
	call("GET", "/v1/admin/monitoring", token, "", 404, "")
	engine, err = endpointLoad(&app.Container{
		DB: client, Config: config.Config{SupabaseURL: db.URL, Environment: "pilot"},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	call("POST", "/v1/pass/checkout", token, "", 503, "SERVICE_UNAVAILABLE")
	if applied.Load() != 1 {
		t.Fatal("pilot must not grant a demo pass")
	}
}
