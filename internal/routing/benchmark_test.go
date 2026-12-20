package routing

import (
	"fmt"
	"net/netip"
	"testing"

	db "dtros.panel/backend/database/generated"
)

// 使用发布接口允许的规则规模，同时覆盖域名、网络和国家。快照构建不计入每次拨号。
func mixedRules(size int) []db.ActiveRoutingRulesRow {
	rows := make([]db.ActiveRoutingRulesRow, size)
	for i := range rows {
		kind, target := "suffix", fmt.Sprintf("site%d.example", i)
		switch i % 3 {
		case 1:
			kind, target = "domain", fmt.Sprintf("host%d.example", i)
		case 2:
			kind, target = "network", fmt.Sprintf("10.%d.%d.0/24", i/256, i%256)
		}
		rows[i] = db.ActiveRoutingRulesRow{Kind: kind, Target: target, Action: "deny", DefaultAction: "allow"}
	}
	rows[size-1].Kind = "country"
	rows[size-1].Target = "JP"
	return rows
}
func BenchmarkRouting(b *testing.B) {
	for _, size := range []int{8, 1000} {
		rows := mixedRules(size)
		s, err := compile(rows)
		if err != nil {
			b.Fatal(err)
		}
		for _, tc := range []struct {
			name, host, country string
			allow               bool
		}{
			{"miss", "cdn.external.example", "US", true}, {"suffix", "a.site0.example", "US", false}, {"country", "cdn.external.example", "JP", false},
		} {
			b.Run(fmt.Sprintf("%d/%s", size, tc.name), func(b *testing.B) {
				ip := netip.MustParseAddr("192.0.2.7")
				b.ReportAllocs()
				for b.Loop() {
					if s.Allows(tc.host, ip, tc.country) != tc.allow {
						b.Fatal("unexpected decision")
					}
				}
			})
		}
	}
}
