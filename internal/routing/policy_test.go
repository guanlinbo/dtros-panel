package routing

import (
	"net/netip"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"dtros.panel/backend/database/generated"
)

func TestPolicy(t *testing.T) {
	rows := []generated.ActiveRoutingRulesRow{
		{Kind: "domain", Target: "safe.example.org", Action: "allow", DefaultAction: "allow"},
		{Kind: "suffix", Target: "example.org", Action: "deny"},
		{Kind: "domain", Target: "xn--bcher-kva.example", Action: "deny"},
		{Kind: "network", Target: "192.0.2.1/32", Action: "deny"},
		{Kind: "network", Target: "2001:db8::/32", Action: "deny"},
		{Kind: "country", Target: "JP", Action: "deny"},
	}
	s, err := compile(rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		host, ip, country string
		ok                bool
	}{
		{"safe.EXAMPLE.ORG.", "192.0.2.2", "US", true}, {"a.example.org", "192.0.2.2", "US", false},
		{"notexample.org", "192.0.2.2", "US", true}, {"bücher.example", "192.0.2.2", "US", false},
		{"safe.example.org", "::ffff:192.0.2.1", "US", false}, {"", "2001:db8::1", "US", false},
		{"", "192.0.2.2", "JP", false}, {"", "192.0.2.2", "", false}, {"", "192.0.2.2", "US", true},
		{"bad..name", "192.0.2.2", "US", false}, {"bad/name", "192.0.2.2", "US", false},
	} {
		if s.Allows(c.host, netip.MustParseAddr(c.ip), c.country) != c.ok {
			t.Errorf("unexpected decision for %+v", c)
		}
	}
	if s.Allows("", netip.Addr{}, "US") {
		t.Fatal("missing IP accepted")
	}
	rows = append(rows, generated.ActiveRoutingRulesRow{VersionID: pgtype.UUID{Valid: true}, DefaultAction: "deny"})
	s, err = compile(rows)
	if err != nil || s.Allows("safe.example.org", netip.MustParseAddr("192.0.2.2"), "US") {
		t.Fatal("default deny ignored")
	}
	for _, bad := range [][]generated.ActiveRoutingRulesRow{nil, {{Kind: "invalid"}}, {{Kind: "network", Target: "bogus"}}} {
		if _, err = compile(bad); err == nil {
			t.Fatal("invalid policy accepted")
		}
	}
}
