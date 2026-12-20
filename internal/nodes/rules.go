package nodes

import (
	"crypto/sha256"
	"encoding/json"
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/idna"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/routing"
)

func Country(code string) bool { return routing.Country(code) }

// Rule 是管理员提交的一条规则。value 为主机或 URL、IP 或网段、国家代码。
type Rule struct {
	Priority int64  `json:"priority"`
	Action   string `json:"action"`
	Kind     string `json:"kind"`
	Value    string `json:"value"`
}

// Canonical 是规范化后的规则，也是节点载荷中的规则格式。
type Canonical struct {
	Priority int64  `json:"priority"`
	Action   string `json:"action"`
	Kind     string `json:"kind"`
	Target   string `json:"target"`
}

func host(value string) (string, bool) {
	v := strings.TrimSpace(value)
	if strings.Contains(v, "://") {
		u, err := url.Parse(v)
		if err != nil || u.User != nil || u.Port() != "" || u.Hostname() == "" {
			return "", false
		}
		v = u.Hostname()
	}
	if v == "" || strings.ContainsAny(v, "*/@:[] ") {
		return "", false
	}
	if _, err := netip.ParseAddr(v); err == nil {
		return "", false
	}
	name, err := idna.Lookup.ToASCII(v)
	if err != nil {
		return "", false
	}
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	if name == "" || len(name) > 253 {
		return "", false
	}
	for label := range strings.SplitSeq(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return "", false
			}
		}
	}
	return name, true
}

func network(value string) (netip.Prefix, bool) {
	v := strings.TrimSpace(value)
	var p netip.Prefix
	if strings.Contains(v, "/") {
		var err error
		if p, err = netip.ParsePrefix(v); err != nil {
			return p, false
		}
	} else {
		a, err := netip.ParseAddr(v)
		if err != nil || a.Zone() != "" {
			return p, false
		}
		p = netip.PrefixFrom(a, a.BitLen())
	}
	if p.Addr().Zone() != "" || p.Addr().Is4In6() {
		return p, false
	}
	return p.Masked(), true
}

// Normalize 校验并规范化规则。优先级重复或任一规则无效时整体拒绝，不静默忽略。
func Normalize(rules []Rule) ([]Canonical, error) {
	if len(rules) > 1000 {
		return nil, auth.Invalid
	}
	out := make([]Canonical, 0, len(rules))
	seen := make(map[int64]bool)
	for _, r := range rules {
		if r.Priority < 0 || seen[r.Priority] || (r.Action != "allow" && r.Action != "deny") {
			return nil, auth.Invalid
		}
		seen[r.Priority] = true
		c := Canonical{Priority: r.Priority, Action: r.Action, Kind: r.Kind}
		switch r.Kind {
		case "domain", "suffix":
			h, ok := host(r.Value)
			if !ok {
				return nil, auth.Invalid
			}
			c.Target = h
		case "network":
			p, ok := network(r.Value)
			if !ok {
				return nil, auth.Invalid
			}
			c.Target = p.String()
		case "country":
			if !Country(r.Value) {
				return nil, auth.Invalid
			}
			c.Target = r.Value
		default:
			return nil, auth.Invalid
		}
		out = append(out, c)
	}
	return out, nil
}

// Payload 是节点获取的规范快照。字段顺序固定，摘要为其 JSON 字节的 SHA-256。
type Payload struct {
	PolicyID      auth.ID     `json:"policy_id"`
	Scope         string      `json:"scope"`
	Target        auth.ID     `json:"target_id"`
	VersionID     auth.ID     `json:"version_id"`
	Revision      int64       `json:"revision"`
	DefaultAction string      `json:"default_action"`
	Rules         []Canonical `json:"rules"`
}

func scopeTarget(p db.RoutingPolicy) auth.ID {
	for _, id := range []auth.ID{p.GroupID, p.NodeID, p.VersionID, p.SubscriptionID} {
		if id.Valid {
			return id
		}
	}
	return auth.ID{}
}

func seal(p Payload) ([]byte, [32]byte, error) {
	if p.Rules == nil {
		p.Rules = []Canonical{}
	}
	raw, err := json.Marshal(p)
	return raw, sha256.Sum256(raw), err
}
