package auth

import (
	"strings"
	"testing"
	"time"

	"dtros.panel/backend/internal/platform/keys"
)

func TestCredentials(t *testing.T) {
	ctx := t.Context()
	s := New(nil, Options{})
	pw := "twelve or more test characters"
	h, err := s.hash(ctx, pw)
	if err != nil || !s.matches(ctx, pw, h) || s.matches(ctx, "incorrect", h) || s.matches(ctx, pw, "$argon2id$v=19$m=999999999$b$z") {
		t.Fatal("password validation")
	}
	if _, err = s.hash(ctx, "short"); err == nil {
		t.Fatal("weak password accepted")
	}
	if _, err = s.hash(ctx, strings.Repeat("a", 257)); err == nil {
		t.Fatal("oversized password accepted")
	}
	for _, bad := range []string{"", "a", "display <a@b.test>", "a@example.org\nBcc:b@example.org"} {
		if _, err = emailAddress(bad); err == nil {
			t.Fatal("invalid email accepted")
		}
	}
}

func TestAccess(t *testing.T) {
	ring, err := keys.Parse(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	s := New(nil, Options{Keys: ring})
	var a Actor
	a.ID.Valid = true
	a.Session.Valid = true
	good, err := s.sign(a, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.parse(good, false)
	if err != nil || got != a {
		t.Fatal("JWT roundtrip")
	}
	expired, err := s.sign(a, time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", expired, good + "x"} {
		if _, err = s.parse(raw, false); err == nil {
			t.Fatal("bad JWT accepted")
		}
	}
	if _, err = s.parse(good, true); err == nil {
		t.Fatal("user JWT accepted as admin")
	}
}

func TestRejectMissingPrerequisites(t *testing.T) {
	ctx := t.Context()
	s := New(nil, Options{})
	if Invalid.Error() == "" {
		t.Fatal("missing error code")
	}
	if _, err := s.ProvisionAdmin(ctx, Provision{}); err == nil {
		t.Fatal("empty admin")
	}
	if _, err := s.ProvisionAdmin(ctx, Provision{Email: "a@example.test", Secret: strings.Repeat("A", 32), OTP: "bad"}); err == nil {
		t.Fatal("missing MFA")
	}
	if err := allowed(ctx, nil, Actor{}, "users.read"); err == nil {
		t.Fatal("user permission")
	}
	if _, err := lockAccount(ctx, nil, Actor{Admin: true}); err == nil {
		t.Fatal("admin/user boundary")
	}
	if _, err := s.login(ctx, Client{}, ID{}, false, nil); err == nil {
		t.Fatal("source missing")
	}
	if err := s.Assign(ctx, Actor{}, Approval{}, ID{}, ID{}, false); err == nil {
		t.Fatal("invalid assignment")
	}
	if err := s.moderate(ctx, Actor{}, Approval{}, "", "", nil); err == nil {
		t.Fatal("wrong principal")
	}
	ext := External{Auth: s}
	if _, err := ext.BeginPasskey(ctx, Actor{}); err == nil {
		t.Fatal("missing RP")
	}
	if _, err := ext.FinishPasskey(ctx, Actor{}, Client{}, "", nil, Proof{}); err == nil {
		t.Fatal("missing RP")
	}
}
