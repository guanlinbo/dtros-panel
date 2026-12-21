// Package nodeagent 运行独立节点，仅通过节点接口与面板交互。
package nodeagent

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"

	"dtros.panel/backend/internal/nodes"
	"dtros.panel/backend/internal/routing"
)

type countries map[netip.Prefix]string

func loadCountries(path string) (countries, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	db := countries{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		raw, cc, _ := strings.Cut(line, ",")
		p, err := netip.ParsePrefix(raw)
		if err != nil || p.Masked() != p || p.Addr().Is4In6() || !routing.Country(cc) || db[p] != "" {
			return nil, errors.New("invalid country file")
		}
		db[p] = cc
	}
	if len(db) == 0 {
		return nil, errors.New("empty country file")
	}
	return db, sc.Err()
}

func (db countries) lookup(ip netip.Addr) string {
	if len(db) == 0 {
		return ""
	}
	for n := ip.BitLen(); n >= 0; n-- {
		if v := db[netip.PrefixFrom(ip, n).Masked()]; v != "" {
			return v
		}
	}
	return ""
}

type grant struct {
	id, plan nodes.ID
	expires  time.Time
	bps      int64
	devices  int64
}

type snapshot struct {
	until       time.Time
	users       map[[28]byte]grant
	keys        map[nodes.ID][28]byte
	members     []member
	common      []routing.Snapshot
	plans, subs map[nodes.ID][]routing.Snapshot
	versions    map[nodes.ID]string
}

func (s *snapshot) allows(g grant, host string, ip netip.Addr, cc string) bool {
	for _, group := range [][]routing.Snapshot{s.common, s.plans[g.plan], s.subs[g.id]} {
		for _, p := range group {
			if !p.Allows(host, ip, cc) {
				return false
			}
		}
	}
	return true
}

func compile(cfg nodes.NodeConfig, geo countries, started time.Time) (*snapshot, *nodes.NewReceipt, error) {
	invalid := errors.New("invalid node snapshot")
	if !cfg.NodeID.Valid || cfg.Users == nil || cfg.Routing == nil {
		return nil, nil, invalid
	}
	s := &snapshot{
		until: started.Add(time.Minute), users: make(map[[28]byte]grant, len(cfg.Users)), keys: make(map[nodes.ID][28]byte, len(cfg.Users)),
		members: make([]member, 0, len(cfg.Users)),
		plans:   make(map[nodes.ID][]routing.Snapshot), subs: make(map[nodes.ID][]routing.Snapshot), versions: make(map[nodes.ID]string),
	}
	seen := make(map[nodes.ID]bool)
	for _, u := range cfg.Users {
		raw, err := base64.RawURLEncoding.Strict().DecodeString(u.Credential)
		key := sha256.Sum224([]byte(u.Credential))
		if err != nil || len(raw) != 32 || !u.SubscriptionID.Valid || !u.VersionID.Valid || u.RateBps < 0 || u.DeviceLimit < 1 || seen[u.SubscriptionID] || s.users[key].id.Valid {
			return nil, nil, invalid
		}
		g := grant{id: u.SubscriptionID, plan: u.VersionID, bps: u.RateBps, devices: u.DeviceLimit}
		if u.ExpiresAt.Valid {
			// 统一为 UTC，快照间比较授权是否变化时不受时区指针影响。
			g.expires = u.ExpiresAt.Time.UTC()
			if g.expires.IsZero() {
				return nil, nil, invalid
			}
		}
		s.users[key] = g
		s.keys[u.SubscriptionID] = key
		s.members = append(s.members, member{id: u.SubscriptionID.String(), credential: u.Credential})
		seen[u.SubscriptionID] = true
	}
	policies := make(map[nodes.ID]bool)
	for _, v := range cfg.Routing {
		var p nodes.Payload
		if json.Unmarshal([]byte(v.Payload), &p) != nil || !p.VersionID.Valid {
			return nil, nil, invalid
		}
		sum := sha256.Sum256([]byte(v.Payload))
		digest := hex.EncodeToString(sum[:])
		failure := &nodes.NewReceipt{VersionID: p.VersionID, State: "failed", Digest: digest, ErrorCode: "invalid_policy"}
		if digest != v.Digest {
			failure.ErrorCode = "digest_mismatch"
			return nil, failure, invalid
		}
		canonical, err := json.Marshal(p)
		if err != nil || string(canonical) != v.Payload || !p.PolicyID.Valid || policies[p.PolicyID] || p.Revision <= 0 || p.Rules == nil || (p.Scope == "global") == p.Target.Valid || s.versions[p.VersionID] != "" {
			return nil, failure, invalid
		}
		input := make([]nodes.Rule, len(p.Rules))
		for i, r := range p.Rules {
			if r.Kind == "country" && len(geo) == 0 {
				failure.ErrorCode = "country_data_required"
				return nil, failure, errors.New("country rules require a local country file")
			}
			input[i] = nodes.Rule{Priority: r.Priority, Action: r.Action, Kind: r.Kind, Value: r.Target}
		}
		normalized, err := nodes.Normalize(input)
		if err != nil || !slices.Equal(normalized, p.Rules) {
			return nil, failure, invalid
		}
		policy, err := routing.Published(p.DefaultAction, p.Rules)
		if err != nil {
			return nil, failure, invalid
		}
		switch p.Scope {
		case "node", "group", "global":
			if p.Scope == "node" && p.Target != cfg.NodeID {
				return nil, failure, invalid
			}
			s.common = append(s.common, policy)
		case "plan":
			s.plans[p.Target] = append(s.plans[p.Target], policy)
		case "subscription":
			s.subs[p.Target] = append(s.subs[p.Target], policy)
		default:
			return nil, failure, invalid
		}
		policies[p.PolicyID] = true
		s.versions[p.VersionID] = digest
	}
	return s, nil, nil
}
