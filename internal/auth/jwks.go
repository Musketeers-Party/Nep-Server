package auth

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type provider struct {
	issuer string
	client *http.Client
	mu     sync.Mutex
	keys   map[string]jwk
	loaded time.Time
	tried  time.Time
}

type jwk struct {
	ID   string `json:"kid"`
	Type string `json:"kty"`
	Alg  string `json:"alg"`
	Use  string `json:"use"`
	Crv  string `json:"crv"`
	X    string `json:"x"`
	Y    string `json:"y"`
	N    string `json:"n"`
	E    string `json:"e"`
}

func (p *provider) key(ctx context.Context, token *jwt.Token) (any, error) {
	kid, _ := token.Header["kid"].(string)
	if kid == "" {
		return nil, errors.New("missing key ID")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	key, ok := p.keys[kid]
	if (!ok || now.Sub(p.loaded) >= 10*time.Minute) && now.Sub(p.tried) >= 5*time.Second {
		p.tried = now
		if keys, err := p.fetch(ctx); err == nil {
			p.keys, p.loaded = keys, now
			key, ok = keys[kid]
		}
	}
	if !ok || now.Sub(p.loaded) >= 10*time.Minute {
		return nil, errors.New("signing key unavailable")
	}
	return key.publicKey(token.Method.Alg())
}

func (p *provider) fetch(ctx context.Context) (map[string]jwk, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		p.issuer+"/.well-known/jwks.json",
		nil,
	)
	if err != nil {
		return nil, err
	}
	res, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("JWKS request failed")
	}
	var payload struct{ Keys []jwk }
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&payload); err != nil {
		return nil, err
	}
	keys := make(map[string]jwk, len(payload.Keys))
	for _, key := range payload.Keys {
		keys[key.ID] = key
	}
	return keys, nil
}

func (j jwk) publicKey(alg string) (any, error) {
	if (j.Alg != "" && j.Alg != alg) ||
		(j.Use != "" && j.Use != "sig") {
		return nil, errors.New("invalid key use")
	}

	switch {
	case alg == "ES256" && j.Type == "EC" && j.Crv == "P-256":
		x, errX := base64.RawURLEncoding.DecodeString(j.X)
		y, errY := base64.RawURLEncoding.DecodeString(j.Y)

		if errX != nil || errY != nil || len(x) != 32 || len(y) != 32 {
			return nil, errors.New("invalid EC coordinates")
		}

		raw := append([]byte{0x04}, x...)
		raw = append(raw, y...)

		if _, err := ecdh.P256().NewPublicKey(raw); err != nil {
			return nil, err
		}

		return &ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     new(big.Int).SetBytes(x),
			Y:     new(big.Int).SetBytes(y),
		}, nil

	case alg == "RS256" && j.Type == "RSA":
		n, e := integer(j.N), integer(j.E)

		if n.BitLen() >= 2048 && e.BitLen() <= 31 &&
			e.Uint64() >= 3 && e.Bit(0) == 1 {
			return &rsa.PublicKey{
				N: n,
				E: int(e.Uint64()),
			}, nil
		}
	}

	return nil, errors.New("invalid signing key")
}

func integer(encoded string) *big.Int {
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return new(big.Int)
	}
	return new(big.Int).SetBytes(data)
}
