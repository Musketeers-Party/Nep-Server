package main

import (
	"bytes"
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

	"nep-server/internal/app"
	"nep-server/internal/config"
	"nep-server/internal/database"
)

func TestUpdateProfileAndAvatar(t *testing.T) {
	const id = "0ac246ac-28e8-44b0-b666-8fde39499a27"
	const prefix = "supabase/" + id + "/"
	jwks, sign := testSupabaseAuth(t)
	var key atomic.Pointer[string]
	supabase := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/auth/v1/.well-known/jwks.json" {
			jwks(w, r)
			return
		}
		if r.URL.Path == "/rest/v1/rpc/nep_account_role" {
			fmt.Fprint(w, `"user"`)
			return
		}
		var body struct {
			ID       string `json:"p_id"`
			Username string `json:"p_username"`
			Key      string `json:"p_key"`
		}
		decodeErr := json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path == "/rest/v1/rpc/nep_username_available" {
			if decodeErr != nil || body.Username != "new-name" || body.ID != "" {
				t.Errorf("unexpected username availability arguments: %+v", body)
			}
			fmt.Fprint(w, "false")
			return
		}
		if decodeErr != nil || body.ID != id {
			t.Error("profile operation did not use verified Supabase identity")
			w.WriteHeader(400)
			return
		}
		result := map[string]string{"id": id, "username": "new-name"}
		switch r.URL.Path {
		case "/rest/v1/rpc/nep_update_username":
			if body.Username != "new-name" {
				t.Errorf("username was not normalized: %q", body.Username)
			}
			_ = json.NewEncoder(w).Encode(result)
		case "/rest/v1/rpc/nep_set_avatar":
			if !strings.HasPrefix(body.Key, prefix) {
				t.Error("avatar key did not use the verified identity")
			}
			result["avatar_key"] = body.Key
			previous := key.Swap(&body.Key)
			_ = json.NewEncoder(w).Encode(map[string]any{"profile": result, "previous_avatar_key": previous})
		case "/rest/v1/rpc/nep_user_profile":
			if avatar := key.Load(); avatar != nil {
				result["avatar_key"] = *avatar
			}
			_ = json.NewEncoder(w).Encode(result)
		default:
			t.Errorf("unexpected RPC path: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer supabase.Close()

	var uploads, deletes atomic.Int32
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/storage/v1/s3/avatars/"+prefix) ||
			!strings.Contains(r.Header.Get("Authorization"), "Credential=fake-access/") {
			t.Error("upload was not sent to the configured bucket and authenticated with S3")
		}
		switch r.Method {
		case "PUT":
			if r.Header.Get("Content-Type") != "image/png" {
				t.Error("unexpected content type")
			}
			if _, err := png.Decode(r.Body); err != nil {
				t.Errorf("invalid PNG storage request: %v", err)
			}
			uploads.Add(1)
			w.WriteHeader(200)
		case "DELETE":
			deletes.Add(1)
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected storage method: %s", r.Method)
			w.WriteHeader(405)
		}
	}))
	defer storage.Close()

	db, err := database.Open(supabase.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	engine, err := endpointLoad(t.Context(), &app.Container{
		DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: config.Config{SupabaseURL: supabase.URL, AvatarS3: config.AvatarS3{
			Endpoint: storage.URL + "/storage/v1/s3", Region: "us-east-1", AccessKeyID: "fake-access", SecretAccessKey: "fake-secret",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	availability := httptest.NewRecorder()
	engine.ServeHTTP(availability, httptest.NewRequest(http.MethodGet,
		"/v1/users/username-availability?username=%20New-Name%20", nil))
	if availability.Code != http.StatusOK || !strings.Contains(availability.Body.String(), `"data":false`) {
		t.Fatalf("unexpected anonymous username availability: %d %s", availability.Code, availability.Body)
	}

	token := sign(supabase.URL, id)
	request := func(method, path, contentType string, body io.Reader, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", contentType)
		out := httptest.NewRecorder()
		engine.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s %s: got %d (%s), want %d", method, path, out.Code, out.Body, want)
		}
		return out.Body.String()
	}
	request("PATCH", "/v1/users/me", "application/json", strings.NewReader(`{"id":"another-user","username":"new-name"}`), 400)
	request("PATCH", "/v1/users/me", "application/json", strings.NewReader(`{"username":" New-Name "}`), 200)
	var valid bytes.Buffer
	if err := png.Encode(&valid, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	upload := func(payload []byte, want int) string {
		t.Helper()
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		file, err := writer.CreateFormFile("avatar", "client-name.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(payload); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return request("POST", "/v1/users/me/avatar", writer.FormDataContentType(), &buf, want)
	}
	upload([]byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), 400)
	first := upload(valid.Bytes(), 200)
	second := upload(valid.Bytes(), 200)
	me := request("GET", "/v1/users/me", "", nil, 200)
	url := fmt.Sprintf(`"avatar_url":%q`, supabase.URL+"/storage/v1/object/public/avatars/"+*key.Load())
	if !strings.Contains(second, url) || !strings.Contains(me, url) || strings.Contains(first, url) {
		t.Fatal("replacement avatar URL was not reflected in the profile")
	}
	if uploads.Load() != 2 || deletes.Load() != 1 {
		t.Fatalf("unexpected S3 counts: %d uploads, %d deletes", uploads.Load(), deletes.Load())
	}
}
