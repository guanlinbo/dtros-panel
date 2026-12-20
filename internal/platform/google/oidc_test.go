package google

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"

	"dtros.panel/backend/internal/platform/config"
)

func TestExchange(t *testing.T) {
	if p, err := New(config.Config{}); err != nil || p != nil {
		t.Fatal("disabled provider")
	}
	if _, err := New(config.Config{GoogleClientID: "incomplete"}); err == nil {
		t.Fatal("partial configuration")
	}
	p, err := New(config.Config{GoogleClientID: "local-client", GoogleSecret: rand.Text(), GoogleRedirect: "https://example.org/callback"})
	if err != nil {
		t.Fatal(err)
	}
	verifier := oauth2.GenerateVerifier()
	u, err := url.Parse(p.URL("state", "nonce", verifier))
	if err != nil {
		t.Fatal(err)
	}
	if u.Query().Get("code_challenge") != oauth2.S256ChallengeFromVerifier(verifier) || u.Query().Get("nonce") != "nonce" || u.Query().Get("state") != "state" {
		t.Fatal("incorrect OAuth request")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://accounts.google.com"
	p.verifier = oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}, &oidc.Config{ClientID: p.oauth.ClientID})
	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": issuer, "aud": p.oauth.ClientID, "nonce": "nonce", "exp": time.Now().Add(time.Minute).Unix(), "sub": "local-id"}).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("code_verifier") != verifier || r.FormValue("code") != "valid" {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "local-test", "id_token": token})
	}))
	defer server.Close()
	p.oauth.Endpoint.TokenURL = server.URL
	if sub, err := p.Subject(t.Context(), "valid", "nonce", verifier); err != nil || sub != "local-id" {
		t.Fatal("exchange failed", err)
	}
	if _, err := p.Subject(t.Context(), "valid", "wrong", verifier); err == nil {
		t.Fatal("accepted wrong nonce")
	}
	if _, err := p.Subject(t.Context(), "invalid", "nonce", verifier); err == nil {
		t.Fatal("accepted failed exchange")
	}
}
