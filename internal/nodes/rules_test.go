package nodes

import (
	"math"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	ok := []struct{ kind, in, out string }{
		{"domain", "Example.COM.", "example.com"},
		{"suffix", "https://bücher.example/a?b", "xn--bcher-kva.example"},
		{"network", "10.1.2.3/8", "10.0.0.0/8"},
		{"network", "2001:db8::1", "2001:db8::1/128"},
		{"network", "192.0.2.1", "192.0.2.1/32"},
		{"country", "JP", "JP"},
	}
	for i, c := range ok {
		got, err := Normalize([]Rule{{int64(i), "deny", c.kind, c.in}})
		if err != nil || got[0].Target != c.out {
			t.Fatalf("%s %q => %+v %v", c.kind, c.in, got, err)
		}
	}
	bad := []Rule{
		{1, "deny", "domain", "*.example.com"}, {1, "deny", "domain", "user@example.com"}, {1, "deny", "domain", "example.com:443"},
		{1, "deny", "domain", "https://u:p@example.com"}, {1, "deny", "domain", "192.0.2.1"}, {1, "deny", "domain", "-a.example"},
		{1, "deny", "domain", ""}, {1, "deny", "domain", "a..b"}, {1, "deny", "network", "::ffff:10.0.0.1"},
		{1, "deny", "network", "fe80::1%eth0"}, {1, "deny", "network", "10.0.0.0/33"}, {1, "deny", "country", "jp"},
		{1, "block", "domain", "a.test"}, {1, "deny", "port", "443"}, {-1, "deny", "domain", "a.test"},
	}
	for _, r := range bad {
		if _, err := Normalize([]Rule{r}); err == nil {
			t.Fatalf("%+v accepted", r)
		}
	}
	if _, err := Normalize([]Rule{{1, "deny", "domain", "a.test"}, {1, "allow", "domain", "b.test"}}); err == nil {
		t.Fatal("duplicate priority accepted")
	}
}

func TestSeal(t *testing.T) {
	a, sumA, _ := seal(Payload{Revision: 1, DefaultAction: "allow"})
	b, sumB, _ := seal(Payload{Revision: 1, DefaultAction: "allow", Rules: []Canonical{}})
	if string(a) != string(b) || sumA != sumB || !strings.Contains(string(a), `"rules":[]`) {
		t.Fatalf("unstable payload %s %s", a, b)
	}
}

func TestCharge(t *testing.T) {
	for _, c := range []struct{ up, down, bps, want int64 }{
		{10, 10, 10000, 20}, {1, 0, 15000, 1}, {3, 0, 5000, 1}, {7, 0, 0, 0},
		{math.MaxInt64, math.MaxInt64, 10000, math.MaxInt64}, {math.MaxInt64, 0, 5000, math.MaxInt64 / 2},
	} {
		if got := charge(c.up, c.down, c.bps); got != c.want {
			t.Fatalf("charge(%d,%d,%d)=%d want %d", c.up, c.down, c.bps, got, c.want)
		}
	}
}
