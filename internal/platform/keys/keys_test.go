package keys

import (
	"strings"
	"testing"
)

func TestRotation(t *testing.T) {
	if _, err := Parse("short"); err == nil {
		t.Fatal("weak secret")
	}
	old := strings.Repeat("12", 32)
	r, err := Parse(old)
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.Seal("email", []byte("private"))
	if err != nil {
		t.Fatal(err)
	}
	newer, err := Parse(strings.Repeat("34", 32) + "," + old)
	if err != nil {
		t.Fatal(err)
	}
	p, err := newer.Open("email", c)
	if err != nil || string(p) != "private" || r.Current() == newer.Current() {
		t.Fatal("rotation failed")
	}
	if _, err = newer.Open("totp", c); err == nil {
		t.Fatal("wrong purpose")
	}
	c[len(c)-1] ^= 1
	if _, err = newer.Open("email", c); err == nil {
		t.Fatal("tampering")
	}
	if _, err = r.Open("", nil); err == nil {
		t.Fatal("short message")
	}
	if _, err = r.Derive("unknown", "jwt"); err == nil {
		t.Fatal("unknown key")
	}
	if string(r.MAC("limit", "x")) == string(r.MAC("code", "x")) {
		t.Fatal("scope collision")
	}
}
