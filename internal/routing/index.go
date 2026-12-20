package routing

import (
	"net/netip"
	"strings"
)

const linearLimit = 16

// 序号从 1 开始，0 表示未匹配。各索引只保留同一键最先出现的规则。
type decision struct {
	rank  int
	allow bool
}

func (a decision) first(b decision) decision {
	if a.rank == 0 || b.rank != 0 && b.rank < a.rank {
		return b
	}
	return a
}

type index struct {
	exact, suffix, country map[string]decision
	networks               map[netip.Prefix]decision
	v4, v6                 []int
}

func build(rules []rule) *index {
	idx := &index{exact: make(map[string]decision), suffix: make(map[string]decision), country: make(map[string]decision), networks: make(map[netip.Prefix]decision)}
	var seen4, seen6 [129]bool
	for i, r := range rules {
		d := decision{i + 1, r.allow}
		switch r.kind {
		case "domain":
			idx.exact[r.target] = idx.exact[r.target].first(d)
		case "suffix":
			idx.suffix[r.target] = idx.suffix[r.target].first(d)
		case "country":
			idx.country[r.target] = idx.country[r.target].first(d)
		case "network":
			p := r.network.Masked()
			idx.networks[p] = idx.networks[p].first(d)
			lengths, seen := &idx.v4, &seen4
			if p.Addr().Is6() {
				lengths, seen = &idx.v6, &seen6
			}
			if n := p.Bits(); !seen[n] {
				*lengths = append(*lengths, n)
				seen[n] = true
			}
		}
	}
	return idx
}

func (idx *index) allows(host string, addr netip.Addr, country string, fallback bool) bool {
	domain := idx.exact[host]
	for name := host; name != ""; {
		domain = domain.first(idx.suffix[name])
		_, name, _ = strings.Cut(name, ".")
	}
	if domain.rank != 0 && !domain.allow {
		return false
	}
	ip := idx.country[country]
	lengths := idx.v4
	if addr.Is6() {
		lengths = idx.v6
	}
	// 网络与国家共用优先级。只查当前地址族实际使用的前缀长度。
	for _, n := range lengths {
		ip = ip.first(idx.networks[netip.PrefixFrom(addr, n).Masked()])
	}
	if ip.rank != 0 {
		return ip.allow
	}
	return domain.rank != 0 || fallback
}
