package routing

import (
	"net/netip"
	"slices"
	"testing"

	db "dtros.panel/backend/database/generated"
)

// 与短策略扫描路径交叉核对。重叠规则必须遵守发布顺序，与前缀长度无关。
func TestIndexMatchesScan(t *testing.T) {
	rows := []db.ActiveRoutingRulesRow{
		{Kind: "domain", Target: "a.example", Action: "allow"},
		{Kind: "suffix", Target: "example", Action: "deny"},
		{Kind: "suffix", Target: "a.example", Action: "allow"},
		{Kind: "domain", Target: "a.example", Action: "deny"},
		{Kind: "network", Target: "10.0.0.0/8", Action: "deny"},
		{Kind: "network", Target: "10.1.0.0/16", Action: "allow"},
		{Kind: "country", Target: "JP", Action: "allow"},
		{Kind: "network", Target: "2001:db8::/32", Action: "deny"},
		{Kind: "network", Target: "2001:db8::/32", Action: "allow"},
		{Kind: "country", Target: "JP", Action: "deny"},
	}
	for _, fallback := range []string{"allow", "deny"} {
		for range 2 {
			slices.Reverse(rows)
			for i := range rows {
				rows[i].DefaultAction = fallback
			}
			scan, err := compile(rows)
			if err != nil {
				t.Fatal(err)
			}
			full, err := compile(append(slices.Clone(rows), rows...))
			if err != nil {
				t.Fatal(err)
			}
			if full.policies[0].lookup == nil || scan.policies[0].lookup != nil {
				t.Fatal("wrong lookup path")
			}
			for _, host := range []string{"", "a.example", "A.EXAMPLE.", "b.a.example", "b.example", "other.test"} {
				for _, raw := range []string{"10.1.0.1", "10.2.0.1", "::ffff:10.1.0.1", "192.0.2.1", "2001:db8::1", "::1"} {
					ip := netip.MustParseAddr(raw)
					for _, cc := range []string{"JP", "US", "XX", ""} {
						got := full.Allows(host, ip, cc)
						if got != scan.Allows(host, ip, cc) || got && (cc == "XX" || cc == "") {
							t.Fatalf("host=%s addr=%s country=%s", host, ip, cc)
						}
					}
				}
			}
		}
	}
	if _, err := compile([]db.ActiveRoutingRulesRow{{Kind: "country", Target: "XX"}}); err == nil {
		t.Fatal("unknown country")
	}
}

func TestConcurrentSnapshot(t *testing.T) {
	s, err := compile(mixedRules(1000))
	if err != nil {
		t.Fatal(err)
	}
	for range 8 {
		t.Run("lookup", func(t *testing.T) {
			t.Parallel()
			for range 100 {
				if s.Allows("ok.example", netip.MustParseAddr("10.0.2.3"), "US") || !s.Allows("ok.example", netip.MustParseAddr("2001:db8::1"), "US") {
					t.Fatal("decision")
				}
			}
		})
	}
}
