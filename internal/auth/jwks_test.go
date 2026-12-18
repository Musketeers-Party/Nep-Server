package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestProviderTokensAndKeyRotation(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var rotated atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/.well-known/jwks.json" {
			http.NotFound(w, r)
			return
		}
		current, kid := key, "first"
		if rotated.Load() {
			current, kid = second, "second"
		}
		encoded := base64.RawURLEncoding
		_ = json.NewEncoder(w).Encode(struct{ Keys []jwk }{Keys: []jwk{{
			ID: kid, Type: "EC", Alg: "ES256", Use: "sig", Crv: "P-256",
			X: encoded.EncodeToString(current.X.FillBytes(make([]byte, 32))),
			Y: encoded.EncodeToString(current.Y.FillBytes(make([]byte, 32))),
		}}})
	}))
	defer server.Close()
	a := newService(nil, server.URL+"/auth/v1")
	const subject = "0ac246ac-28e8-44b0-b666-8fde39499a27"
	now := time.Now()
	sign := func(private *ecdsa.PrivateKey, kid, audience string, exp time.Time) string {
		t.Helper()
		token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
			"iss": a.provider.issuer, "sub": subject, "aud": audience, "exp": exp.Unix(),
			"is_anonymous": true, "role": "admin",
		})
		token.Header["kid"] = kid
		raw, err := token.SignedString(private)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	valid := sign(key, "first", "authenticated", now.Add(time.Hour))
	caller, err := a.verify(t.Context(), valid)
	if err != nil || caller.ID != subject || !caller.Anonymous {
		t.Fatalf("valid token rejected: %+v %v", caller, err)
	}
	legacy, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer: "nep-server", Subject: subject, Audience: jwt.ClaimStrings{"nep-api"},
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}).SignedString([]byte("test-secret-not-used-in-production"))
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		legacy,
		sign(key, "first", "wrong-audience", now.Add(time.Hour)),
		sign(key, "first", "authenticated", now.Add(-time.Hour)),
		sign(second, "first", "authenticated", now.Add(time.Hour)),
	} {
		if _, err := a.verify(t.Context(), raw); err == nil {
			t.Fatal("accepted invalid token")
		}
	}
	rotated.Store(true)
	a.provider.tried = now.Add(-time.Minute)
	if got, err := a.verify(t.Context(), sign(second, "second", "authenticated", now.Add(time.Hour))); got.ID != subject || err != nil {
		t.Fatalf("valid rotated token rejected: %+v %v", got, err)
	}
	if _, err := a.verify(t.Context(), valid); err == nil {
		t.Fatal("accepted a removed signing key")
	}
}
