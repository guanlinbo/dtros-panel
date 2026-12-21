// Package routing 对已经授权的订阅和节点执行目标访问判定。
package routing

import (
	"context"
	"errors"
	"net/netip"
	"strings"

	"golang.org/x/net/idna"

	"dtros.panel/backend/database/generated"
)

type rule struct {
	kind, target string
	network      netip.Prefix
	allow        bool
}

type policy struct {
	rules        []rule
	fallback     bool
	needsCountry bool
	lookup       *index
}

type Snapshot struct{ policies []policy }

// Load 在配置变更时加载。调用方负责认证、订阅有效期和节点组授权。
func Load(ctx context.Context, q *generated.Queries, scope generated.ActiveRoutingRulesParams) (Snapshot, error) {
	rows, err := q.ActiveRoutingRules(ctx, scope)
	if err != nil {
		return Snapshot{}, err
	}
	return compile(rows)
}

func compile(rows []generated.ActiveRoutingRulesRow) (Snapshot, error) {
	var s Snapshot
	if len(rows) == 0 {
		return s, errors.New("unknown subscription or node")
	}
	for i, row := range rows {
		if i == 0 || row.VersionID != rows[i-1].VersionID {
			s.policies = append(s.policies, policy{fallback: row.DefaultAction == "allow"})
		}
		p := &s.policies[len(s.policies)-1]
		r := rule{kind: row.Kind, target: row.Target, allow: row.Action == "allow"}
		switch r.kind {
		case "":
			continue // 无规则的策略仍须执行默认动作
		case "domain", "suffix":
		case "network":
			prefix, err := netip.ParsePrefix(row.Target)
			if err != nil || prefix.Addr().Is4In6() {
				return Snapshot{}, errors.New("invalid network")
			}
			r.network = prefix
		case "country":
			if !Country(r.target) {
				return Snapshot{}, errors.New("invalid country")
			}
			p.needsCountry = true
		default:
			return Snapshot{}, errors.New("unsupported routing rule")
		}
		p.rules = append(p.rules, r)
	}
	for i := range s.policies {
		p := &s.policies[i]
		if len(p.rules) > linearLimit {
			p.lookup = build(p.rules)
			p.rules = nil
		}
	}
	return s, nil
}

// Allows 对每一个将要拨号的地址分别求值。country 必须来自可信的目标 IP 归属库。
func (s Snapshot) Allows(host string, addr netip.Addr, country string) bool {
	if len(s.policies) == 0 || !addr.IsValid() || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if host != "" {
		name, err := idna.Lookup.ToASCII(host)
		if err != nil {
			return false
		}
		host = strings.TrimSuffix(strings.ToLower(name), ".")
		if len(host) > 253 || host == "" || strings.Contains(host, "..") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
			return false
		}
	}
	for _, p := range s.policies {
		if !p.allows(host, addr, country) {
			return false
		}
	}
	return true
}

func (p policy) allows(host string, addr netip.Addr, country string) bool {
	if p.needsCountry && !Country(country) {
		return false
	}
	if p.lookup != nil {
		return p.lookup.allows(host, addr, country, p.fallback)
	}
	// 主机与实际地址独立首匹配，避免域名白名单绕过网络限制。
	var domainHit, ipHit bool
	for _, r := range p.rules {
		var matched bool
		switch r.kind {
		case "domain", "suffix":
			if domainHit {
				continue
			}
			matched = host == r.target || (r.kind == "suffix" && strings.HasSuffix(host, "."+r.target))
			domainHit = matched
		case "network", "country":
			if ipHit {
				continue
			}
			matched = (r.kind == "network" && r.network.Contains(addr)) || (r.kind == "country" && r.target == country)
			ipHit = matched
		}
		if matched && !r.allow {
			return false
		}
	}
	return domainHit || ipHit || p.fallback
}

type PublishedRule struct {
	Priority int64  `json:"priority"`
	Action   string `json:"action"`
	Kind     string `json:"kind"`
	Target   string `json:"target"`
}

// Published 将单个已规范化的发布版本交给与数据库相同的匹配器。
func Published(action string, rules []PublishedRule) (Snapshot, error) {
	if action != "deny" && action != "allow" {
		return Snapshot{}, errors.New("invalid default action")
	}
	rows := make([]generated.ActiveRoutingRulesRow, 0, len(rules)+1)
	rows = append(rows, generated.ActiveRoutingRulesRow{DefaultAction: action})
	for i, r := range rules {
		if r.Kind == "" || (r.Action != "deny" && r.Action != "allow") || r.Priority < 0 || (i > 0 && rules[i-1].Priority >= r.Priority) {
			return Snapshot{}, errors.New("invalid ordered rule")
		}
		rows = append(rows, generated.ActiveRoutingRulesRow{Kind: r.Kind, Target: r.Target, Action: r.Action, DefaultAction: action})
	}
	return compile(rows)
}
