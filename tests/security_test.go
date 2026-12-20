//go:build integration

package tests

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"dtros.panel/backend/internal/auth"
)

// 仅模拟提供方接口，另在 google 包校验真实协议库的签名、nonce 和 PKCE。
type oidcFixture struct{}

func (oidcFixture) URL(state, _, _ string) string { return state }
func (oidcFixture) Subject(_ context.Context, code, nonce, verifier string) (string, error) {
	if code == "invalid" || nonce == "" || verifier == "" {
		return "", auth.Denied
	}
	return code, nil
}

func TestExternal(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	email, pw := "external@example.test", rand.Text()
	c.register(t, email, pw)
	tok := c.login(t, email, pw, "")
	actor, err := c.service.Authorize(ctx, tok.Access, false)
	requireOK(t, err)
	ext := auth.External{Auth: c.service, Google: oidcFixture{}}
	client := auth.Client{IP: netip.MustParseAddr("127.0.0.1")}
	c.call(t, "POST", "auth/google/finish", "", body{"code": "invalid", "challenge": "unknown", "state": "bad"}, 503)
	begin, err := ext.BeginGoogle(ctx, actor)
	requireOK(t, err)
	if _, err = ext.FinishGoogle(ctx, actor, client, begin.Challenge, "wrong", "subject", auth.Proof{}); err == nil {
		t.Fatal("accepted incorrect state")
	}
	if _, err = ext.FinishGoogle(ctx, actor, client, begin.Challenge, begin.URL, "subject", auth.Proof{}); err == nil {
		t.Fatal("accepted consumed state")
	}
	finish := func(a auth.Actor, code, password string) error {
		b, err := ext.BeginGoogle(ctx, a)
		requireOK(t, err)
		_, err = ext.FinishGoogle(ctx, a, client, b.Challenge, b.URL, code, auth.Proof{Password: password})
		return err
	}
	if finish(auth.Actor{}, "invalid", "") == nil || finish(auth.Actor{}, "unlinked", "") == nil || finish(actor, "subject", "wrong") == nil {
		t.Fatal("external login bypass")
	}
	requireOK(t, finish(actor, "subject", pw))
	requireOK(t, finish(auth.Actor{}, "subject", ""))
	c.call(t, "POST", "user/passkey/begin", tok.Access, nil, 200)
	for _, path := range []string{"auth/passkey/", "user/passkey/"} {
		access := ""
		if path[0] == 'u' {
			access = tok.Access
		}
		var data auth.PasskeyBegin
		requireOK(t, json.Unmarshal(c.call(t, "POST", path+"begin", access, nil, 200), &data))
		b := body{"challenge": data.Challenge, "credential": body{}}
		if access != "" {
			b["password"] = pw
		}
		c.call(t, "POST", path+"finish", access, b, 400)
	}
}

func TestSecurityBoundaries(t *testing.T) {
	c := setup(t)
	email, pw := "test@example.test", rand.Text()
	c.register(t, email, pw)
	tok := c.login(t, email, pw, "")
	access := tok.Access
	c.call(t, "POST", "auth/code", "", body{"email": "invalid", "purpose": "reset"}, 400)
	c.call(t, "POST", "auth/code", "", body{"email": "absent@example.test", "purpose": "reset"}, 200)
	c.call(t, "POST", "auth/reset", "", body{"email": email, "password": "short", "code": "12345678"}, 400)
	c.call(t, "POST", "auth/reset", "", body{"email": "absent@example.test", "password": pw, "code": "12345678"}, 401)
	c.call(t, "POST", "auth/login", "", body{"email": "bad", "password": pw}, 400)
	c.call(t, "POST", "auth/login", "", body{"email": email, "password": strings.Repeat("a", 66000)}, 413)
	c.call(t, "POST", "auth/refresh", "", body{"refresh_token": "invalid"}, 401)
	c.call(t, "PATCH", "user/profile", access, body{"display_name": "  "}, 400)
	for _, path := range []string{"user/close", "user/totp/disable", "user/password", "user/identities/unlink"} {
		b := body{"password": "bad"}
		switch path {
		case "user/totp/disable":
			b["otp"] = "invalid"
		case "user/password":
			b["new_password"] = pw
		case "user/identities/unlink":
			b["identity_id"] = tok.Session
		}
		c.call(t, "POST", path, access, b, 401)
	}
	c.call(t, "POST", "user/identities/unlink", access, body{"identity_id": tok.Session, "password": pw}, 401)
	c.call(t, "POST", "user/email", access, body{"email": "bad", "password": pw, "code": "12345678"}, 400)
	c.call(t, "POST", "user/password", access, body{"password": pw, "new_password": "short"}, 400)
	exec(t, c.pool, "DELETE FROM auth_limits")
	reset := c.code(t, email, "reset", "")
	for range 5 {
		c.call(t, "POST", "auth/reset", "", body{"email": email, "password": pw, "code": "abcdefgh"}, 401)
	}
	c.call(t, "POST", "auth/reset", "", body{"email": email, "password": pw, "code": reset}, 401)
	c.call(t, "POST", "auth/reset", "", body{"email": email, "password": pw, "code": "1"}, 400)
	var data auth.Enrollment
	requireOK(t, json.Unmarshal(c.call(t, "POST", "user/totp/begin", access, nil, 200), &data))
	u, err := url.Parse(data.URI)
	requireOK(t, err)
	b := body{"password": "bad", "challenge": data.Challenge, "otp": otpCode(t, u.Query().Get("secret"), 0)}
	c.call(t, "POST", "user/totp/enable", access, b, 401)
	c.call(t, "POST", "user/totp/enable", access, b, 401)
	requireOK(t, json.Unmarshal(c.call(t, "POST", "user/totp/begin", access, nil, 200), &data))
	b["challenge"] = data.Challenge
	b["otp"] = "invalid"
	c.call(t, "POST", "user/totp/enable", access, b, 401)
	exec(t, c.pool, "UPDATE sessions SET expires_at=now()+interval '3 minutes'")
	c.call(t, "POST", "auth/refresh", "", body{"refresh_token": tok.Refresh}, 200)
	exec(t, c.pool, "UPDATE sessions SET expires_at=now()")
	c.call(t, "GET", "user/profile", access, nil, 401)
}

func TestRequestPolicy(t *testing.T) {
	c := setup(t)
	for _, tc := range []struct {
		payload, content, remote string
		want                     int
	}{
		{"{}", "text/plain", "127.0.0.1:42", 415},
		{"{} {}", "application/json", "127.0.0.1:42", 400},
		{"{", "application/json", "127.0.0.1:42", 400},
		{"{}", "application/json", "invalid", 400},
		{"{}", "application/json", "invalid:3000", 400},
	} {
		r := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(tc.payload))
		r.RemoteAddr = tc.remote
		r.Header.Set("Content-Type", tc.content)
		w := httptest.NewRecorder()
		c.handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("got HTTP %d, expected %d", w.Code, tc.want)
		}
	}
	for _, path := range []string{"auth/code", "auth/login", "auth/register", "auth/reset", "auth/refresh", "admin/auth/login", "admin/auth/refresh", "auth/google/finish", "auth/passkey/finish", "auth/passkey/begin"} {
		c.call(t, "POST", path, "", body{}, 400)
	}
	for range 8 {
		c.call(t, "POST", "auth/login", "", body{"email": "unknown@example.test", "password": "fake"}, 401)
	}
	c.call(t, "POST", "auth/login", "", body{"email": "unknown@example.test", "password": "fake"}, 429)
}
