//go:build integration

package tests

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/nodes"
	"dtros.panel/backend/internal/plan"
)

func nodeHeader(token string) http.Header { return http.Header{"Authorization": {"Node " + token}} }

func TestNodes(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	reset := func() { exec(t, c.pool, "DELETE FROM auth_limits") }

	// 节点登记与凭证隔离。
	c.call(t, "POST", "admin/nodes", admin, body{"name": "bad", "region": "XX", "endpoint": "a:1", "multiplier_bps": 10000, "otp": next()}, 400)
	hk := decode[nodes.Created](t, c.call(t, "POST", "admin/nodes", admin, body{"name": "hk-1", "region": "HK", "endpoint": "trojan://hk-1.example.test:443", "tags": []string{"premium"}, "multiplier_bps": 15000, "otp": next()}, 200))
	jp := decode[nodes.Created](t, c.call(t, "POST", "admin/nodes", admin, body{"name": "jp-1", "region": "JP", "endpoint": "jp-1.example.test:443", "multiplier_bps": 10000, "otp": next()}, 200))
	c.call(t, "POST", "admin/nodes", admin, body{"name": "hk-1", "region": "HK", "endpoint": "x:1", "multiplier_bps": 1, "otp": next()}, 409)
	node := func(token, method, path string, payload body, status int) []byte {
		t.Helper()
		return c.callWith(t, nodeHeader(token), method, "node/"+path, "", payload, status)
	}
	node(hk.Token, "POST", "heartbeat", body{"load_bps": 10001, "connections": 0}, 400)
	node(hk.Token, "POST", "heartbeat", body{"load_bps": 2500, "connections": 7}, 200)
	node(jp.Token, "POST", "heartbeat", body{"load_bps": 0, "connections": 0}, 200)
	node("node_forged", "POST", "heartbeat", body{"load_bps": 0, "connections": 0}, 401)
	c.callWith(t, http.Header{"Authorization": {"Bearer " + admin}}, "GET", "node/users", "", nil, 401)
	c.call(t, "GET", "admin/nodes", "", nil, 401)
	listed := decode[[]struct {
		ID       auth.ID
		Status   string
		GroupIDs []auth.ID `json:"group_ids"`
	}](t, c.call(t, "GET", "admin/nodes", admin, nil, 200))
	if len(listed) != 2 || listed[0].Status != "online" || listed[1].Status != "online" {
		t.Fatalf("nodes %+v", listed)
	}
	var tokens int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM node_credentials WHERE digest=sha256(convert_to($1,'UTF8'))", hk.Token).Scan(&tokens))
	if tokens != 1 {
		t.Fatal("node token digest not stored")
	}

	// 成员维护与套餐、订阅。
	group := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/node-groups", admin, body{"name": "asia", "otp": next()}, 200)).ID
	member := func(n auth.ID, action string, status int) {
		c.call(t, "POST", "admin/node-groups/"+group.String()+"/members", admin, body{"node_id": n, "action": action, "otp": next()}, status)
	}
	member(hk.ID, "add", 200)
	member(hk.ID, "add", 200)
	member(jp.ID, "remove", 404)
	member(hk.ID, "join", 400)
	trial := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, body{"name": "Trial", "description": "", "period": "trial", "period_count": 3, "price": "0", "currency": "USD",
		"quota_bytes": "1000", "device_limit": 2, "rate_bps": "0", "renewable": false, "upgradable": false, "reset_rule": "none", "tier": 0, "group_ids": []auth.ID{group}, "otp": next()}, 200))
	c.call(t, "PATCH", "admin/plans/"+trial.PlanID.String(), admin, body{"public": true, "sort_weight": 1, "stock": nil, "otp": next()}, 200)
	aliceID, alice := c.member(t, "alice@example.test")
	sub, err := c.subs.Trial(ctx, aliceID, trial.VersionID)
	requireOK(t, err)
	users := func(token string) []nodes.User {
		t.Helper()
		return decode[[]nodes.User](t, node(token, "GET", "users", nil, 200))
	}
	if u := users(hk.Token); len(u) != 0 {
		t.Fatalf("subscription without key served: %+v", u)
	}
	key := decode[struct{ Key string }](t, c.call(t, "POST", "subscriptions/"+sub.String()+"/key", alice, body{"rotate": true}, 200)).Key
	feed := decode[struct{ Credential string }](t, c.callWith(t, http.Header{"X-Subscription-Key": {key}, "X-Device-Id": {"device-0123456789"}}, "GET", "subscription/feed?format=json", "", nil, 200))
	served := users(hk.Token)
	if len(served) != 1 || served[0].SubscriptionID != sub || served[0].Credential != feed.Credential || served[0].DeviceLimit != 2 {
		t.Fatalf("node users %+v, feed credential %q", served, feed.Credential)
	}
	// 授权快照在同一只读事务中给出订阅、套餐版本与路由。
	snapshot := func(token string) nodes.NodeConfig {
		t.Helper()
		return decode[nodes.NodeConfig](t, node(token, "GET", "snapshot", nil, 200))
	}
	if s := snapshot(hk.Token); s.NodeID != hk.ID || s.Routing == nil || len(s.Users) != 1 || s.Users[0].Credential != feed.Credential ||
		s.Users[0].VersionID != trial.VersionID || !s.Users[0].ExpiresAt.Valid {
		t.Fatalf("node snapshot %+v", s)
	}
	if s := snapshot(jp.Token); len(s.Users) != 0 || s.NodeID != jp.ID {
		t.Fatal("snapshot of node outside group serves subscription")
	}
	node(admin, "GET", "snapshot", nil, 401)
	// 三种导入地址走相同的设备槽和密钥，不允许拿到其他组的节点。
	imports := "subscriptions/" + sub.String() + "/imports"
	header := http.Header{"X-Device-Id": {"70a82680-d431-4f0f-9cd9-7f3fcb47727d"}}
	c.call(t, "GET", imports, alice, nil, 400)
	type importLink struct {
		Token     string
		Available int
		Formats   map[string]int
	}
	link := decode[importLink](t, c.callWith(t, header, "GET", imports, alice, nil, 200))
	if link.Available != 1 || link.Token == "" || strings.Contains(link.Token, key) ||
		link.Formats["clash"] != 1 || link.Formats["surge"] != 1 || link.Formats["links"] != 1 || len(link.Formats) != 4 {
		t.Fatal("import metadata")
	}
	checkProfile := func(format, token string, want int) {
		t.Helper()
		resp := c.request("GET", "subscription/import/"+format+"/"+token, "", nil)
		if resp.Code != want || resp.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("profile %s status %d want %d", format, resp.Code, want)
		}
		if want != 200 {
			return
		}
		text := resp.Body.String()
		if !strings.Contains(text, feed.Credential) || strings.Contains(text, key) || strings.Contains(text, "jp-1") || !strings.Contains(text, "hk-1.example.test") || resp.Header().Get("Content-Disposition") == "" {
			t.Fatal("wrong feed contents")
		}
		if format == "sing-box" && !json.Valid(resp.Body.Bytes()) {
			t.Fatal("invalid sing-box profile")
		}
	}
	for _, format := range []string{"clash", "sing-box", "surge"} {
		checkProfile(format, link.Token, 200)
	}
	checkProfile("text", link.Token, 400)
	checkProfile("clash", "bad", 401)
	checkProfile("clash", "A"+link.Token[1:], 401)
	secondDevice := decode[struct{ Token string }](t, c.callWith(t, http.Header{"X-Device-Id": {"c91d32d6-4e54-49c1-b5c0-29f154acf202"}}, "GET", imports, alice, nil, 200))
	checkProfile("clash", secondDevice.Token, 401)

	// 节点上报端点后导出新协议，REALITY 排在首位；非法上报整体拒绝且不改动已有端点。证书由公共 CA 签发，配置中不出现跳过校验或指纹。
	reality := body{"protocol": "vless_reality", "port": 443, "server_name": "hk-1.example.test", "reality_public_key": strings.Repeat("A", 43),
		"reality_short_id": "0123abcd", "flow": "xtls-rprx-vision", "obfs_password": ""}
	hy2 := body{"protocol": "hysteria2", "port": 443, "server_name": "hk-1.example.test", "reality_public_key": "", "reality_short_id": "",
		"flow": "", "obfs_password": "obfs_1"}
	anytls := body{"protocol": "anytls", "port": 9443, "server_name": "hk-1.example.test", "reality_public_key": "", "reality_short_id": "",
		"flow": "", "obfs_password": ""}
	for _, bad := range []body{
		{"host": "", "endpoints": []body{}},
		{"host": "10.0.0.1", "endpoints": []body{reality}},
		{"host": "", "endpoints": []body{reality, reality}},
		{"host": "", "endpoints": []body{{"protocol": "vless_reality", "port": 443, "server_name": "hk-1.example.test", "reality_public_key": "short",
			"reality_short_id": "", "flow": "", "obfs_password": ""}}},
		{"host": "", "endpoints": []body{{"protocol": "anytls", "port": 9443, "server_name": "hk-1.example.test", "reality_public_key": "",
			"reality_short_id": "", "flow": "", "obfs_password": "x"}}},
		{"host": "", "endpoints": []body{{"protocol": "hysteria2", "port": 443, "server_name": "203.0.113.9", "reality_public_key": "",
			"reality_short_id": "", "flow": "", "obfs_password": ""}}},
		{"host": "", "endpoints": []body{{"protocol": "hysteria2", "port": 443, "server_name": "hk-1.example.test", "reality_public_key": "",
			"reality_short_id": "", "flow": "", "obfs_password": "", "certificate_sha256": strings.Repeat("ab", 32)}}},
	} {
		node(hk.Token, "POST", "endpoints", bad, 400)
	}
	node(hk.Token, "POST", "endpoints", body{"host": "", "endpoints": []body{anytls, hy2, reality}}, 200)
	profile := c.request("GET", "subscription/import/clash/"+link.Token, "", nil).Body.String()
	iVLESS, iHy2, iAnyTLS := strings.Index(profile, "type: vless"), strings.Index(profile, "type: hysteria2"), strings.Index(profile, "type: anytls")
	if iVLESS < 0 || iHy2 < iVLESS || iAnyTLS < iHy2 || !strings.Contains(profile, "public-key: \""+strings.Repeat("A", 43)+"\"") ||
		!strings.Contains(profile, "obfs-password: \"obfs_1\"") || strings.Contains(profile, "type: trojan") || !strings.Contains(profile, "server: \"192.0.2.1\"") ||
		strings.Contains(profile, "skip-cert-verify") || strings.Contains(profile, "fingerprint: \"") {
		t.Fatalf("clash profile with endpoints:\n%s", profile)
	}
	box := c.request("GET", "subscription/import/sing-box/"+link.Token, "", nil)
	if box.Code != 200 || !strings.Contains(box.Body.String(), `"type":"anytls"`) || strings.Contains(box.Body.String(), "insecure") ||
		strings.Contains(box.Body.String(), "certificate_public_key_sha256") {
		t.Fatalf("sing-box profile %d %s", box.Code, box.Body.String())
	}
	shared := c.request("GET", "subscription/import/links/"+link.Token, "", nil)
	decoded, _ := base64.StdEncoding.DecodeString(shared.Body.String())
	if shared.Code != 200 || !strings.HasPrefix(string(decoded), "vless://") || strings.Count(string(decoded), "\n") != 2 ||
		!strings.Contains(string(decoded), "hysteria2://") || strings.Contains(string(decoded), "insecure") {
		t.Fatalf("links profile %d %q", shared.Code, decoded)
	}
	if w := c.request("GET", "subscription/import/surge/"+link.Token, "", nil); w.Code != 503 {
		t.Fatalf("surge without exportable endpoints status %d", w.Code)
	}
	// 导入信息按格式给出可导出项数：未开启 Trojan 时 Surge 为 0，前端据此提示。
	if again := decode[importLink](t, c.callWith(t, header, "GET", imports, alice, nil, 200)); again.Available != 3 ||
		again.Formats["clash"] != 3 || again.Formats["sing-box"] != 3 || again.Formats["links"] != 3 || again.Formats["surge"] != 0 {
		t.Fatalf("import formats after endpoints %+v", again)
	}
	node(hk.Token, "POST", "endpoints", body{"host": "hk-1.example.test", "endpoints": []body{reality}}, 200)
	if profile = c.request("GET", "subscription/import/clash/"+link.Token, "", nil).Body.String(); strings.Contains(profile, "hysteria2") || !strings.Contains(profile, "server: \"hk-1.example.test\"") {
		t.Fatalf("endpoints not replaced:\n%s", profile)
	}
	adminNodes := decode[[]nodes.AdminNode](t, c.call(t, "GET", "admin/nodes", admin, nil, 200))
	for _, n := range adminNodes {
		want := 0
		if n.ID == hk.ID {
			want = 1
		}
		if len(n.Protocols) != want || (want == 1 && (n.Protocols[0].Protocol != "vless_reality" || n.Protocols[0].Host != "hk-1.example.test")) {
			t.Fatalf("admin node %s protocols %+v", n.Name, n.Protocols)
		}
	}
	if len(users(jp.Token)) != 0 {
		t.Fatal("node outside group serves subscription")
	}
	c.call(t, "PATCH", "admin/nodes/"+hk.ID.String(), admin, body{"maintenance": true, "multiplier_bps": 15000, "otp": next()}, 200)
	checkProfile("clash", link.Token, 503)
	if len(users(hk.Token)) != 0 || len(snapshot(hk.Token).Users) != 0 {
		t.Fatal("maintenance node serves users")
	}
	node(hk.Token, "POST", "heartbeat", body{"load_bps": 0, "connections": 0}, 200)
	c.call(t, "PATCH", "admin/nodes/"+hk.ID.String(), admin, body{"maintenance": false, "multiplier_bps": 15000, "otp": next()}, 200)
	node(hk.Token, "POST", "heartbeat", body{"load_bps": 0, "connections": 0}, 200)
	rotated := decode[struct{ Key string }](t, c.call(t, "POST", "subscriptions/"+sub.String()+"/key", alice, body{"rotate": true}, 200)).Key
	if u := users(hk.Token); len(u) != 1 || u[0].Credential == feed.Credential || rotated == key {
		t.Fatal("rotated subscription key kept proxy credential")
	}

	checkProfile("surge", link.Token, 401)
	if strings.Contains(c.logs.String(), link.Token) {
		t.Fatal("profile token logged")
	}
	// 路由策略：草稿不下发，发布冻结并给出摘要，节点回执必须与摘要一致。
	c.call(t, "POST", "admin/routing/policies", admin, body{"name": "bad", "scope": "global", "target_id": group, "otp": next()}, 400)
	global := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/routing/policies", admin, body{"name": "baseline", "scope": "global", "otp": next()}, 200)).ID
	scoped := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/routing/policies", admin, body{"name": "hk only", "scope": "node", "target_id": hk.ID, "otp": next()}, 200)).ID
	draft := func(policy auth.ID, rules []body, status int) nodes.DraftResult {
		t.Helper()
		return decode[nodes.DraftResult](t, c.call(t, "POST", "admin/routing/policies/"+policy.String()+"/versions", admin, body{"default_action": "allow", "rules": rules, "otp": next()}, status))
	}
	for _, bad := range [][]body{
		{{"priority": 1, "action": "deny", "kind": "suffix", "value": "*.example.org"}},
		{{"priority": 1, "action": "deny", "kind": "country", "value": "XX"}},
		{{"priority": 1, "action": "deny", "kind": "network", "value": "::ffff:192.0.2.1"}},
		{{"priority": 1, "action": "deny", "kind": "domain", "value": "a.test"}, {"priority": 1, "action": "allow", "kind": "domain", "value": "b.test"}},
	} {
		c.call(t, "POST", "admin/routing/policies/"+global.String()+"/versions", admin, body{"default_action": "allow", "rules": bad, "otp": next()}, 400)
	}
	rules := []body{
		{"priority": 10, "action": "deny", "kind": "suffix", "value": "https://Bücher.Example./path"},
		{"priority": 20, "action": "deny", "kind": "network", "value": "192.0.2.77/24"},
		{"priority": 30, "action": "deny", "kind": "country", "value": "KP"},
	}
	first := draft(global, rules, 200)
	if first.Revision != 1 {
		t.Fatalf("revision %d", first.Revision)
	}
	snapshots := func(token string) []nodes.Snapshot {
		return decode[[]nodes.Snapshot](t, node(token, "GET", "routing", nil, 200))
	}
	if n := len(snapshots(hk.Token)); n != 0 {
		t.Fatalf("draft delivered to %d", n)
	}
	receipt := func(token string, version auth.ID, state, digest, code string, status int) {
		node(token, "POST", "routing/receipts", body{"version_id": version, "state": state, "digest": digest, "error_code": code}, status)
	}
	receipt(hk.Token, first.VersionID, "applied", "", "", 404)
	pub := decode[nodes.Published](t, c.call(t, "POST", "admin/routing/versions/"+first.VersionID.String()+"/publish", admin, body{"otp": next()}, 200))
	c.call(t, "POST", "admin/routing/versions/"+first.VersionID.String()+"/publish", admin, body{"otp": next()}, 409)
	reject(t, c.pool, "23514", "UPDATE routing_rules SET priority=99 WHERE routing_version_id='"+first.VersionID.String()+"'")
	snaps := snapshots(jp.Token)
	if len(snaps) != 1 || snaps[0].Digest != pub.Digest {
		t.Fatalf("jp snapshots %+v", snaps)
	}
	sum := sha256.Sum256([]byte(snaps[0].Payload))
	if hex.EncodeToString(sum[:]) != pub.Digest {
		t.Fatal("snapshot payload does not hash to published digest")
	}
	want := `"rules":[{"priority":10,"action":"deny","kind":"suffix","target":"xn--bcher-kva.example"},{"priority":20,"action":"deny","kind":"network","target":"192.0.2.0/24"},{"priority":30,"action":"deny","kind":"country","target":"KP"}]}`
	if got := snaps[0].Payload; len(got) < len(want) || got[len(got)-len(want):] != want {
		t.Fatalf("canonical payload %s", got)
	}
	receipt(hk.Token, first.VersionID, "applied", hex.EncodeToString(make([]byte, 32)), "", 409)
	receipt(hk.Token, first.VersionID, "applied", pub.Digest, "", 200)
	receipt(jp.Token, first.VersionID, "failed", "", "", 400)
	receipt(jp.Token, first.VersionID, "failed", "", "disk_full", 200)
	receipt(jp.Token, first.VersionID, "pending", "", "", 400)
	got := decode[[]nodes.Receipt](t, c.call(t, "GET", "admin/routing/versions/"+first.VersionID.String()+"/receipts", admin, nil, 200))
	if len(got) != 2 {
		t.Fatalf("receipts %+v", got)
	}
	states := map[auth.ID]nodes.Receipt{got[0].NodeID: got[0], got[1].NodeID: got[1]}
	if states[hk.ID].State != "applied" || states[jp.ID].State != "failed" || states[jp.ID].ErrorCode != "disk_full" {
		t.Fatalf("receipts %+v", got)
	}
	// 节点范围策略只下发给目标节点；回滚以新修订复制旧规则，摘要随修订变化。
	nodeOnly := draft(scoped, nil, 200)
	c.call(t, "POST", "admin/routing/versions/"+nodeOnly.VersionID.String()+"/publish", admin, body{"otp": next()}, 200)
	if len(snapshots(hk.Token)) != 2 || len(snapshots(jp.Token)) != 1 {
		t.Fatal("node scoped policy leaked")
	}
	second := draft(global, nil, 200)
	c.call(t, "POST", "admin/routing/versions/"+second.VersionID.String()+"/publish", admin, body{"otp": next()}, 200)
	rollback := draft(global, rules, 200)
	back := decode[nodes.Published](t, c.call(t, "POST", "admin/routing/versions/"+rollback.VersionID.String()+"/publish", admin, body{"otp": next()}, 200))
	if back.Revision != 3 || back.Digest == pub.Digest {
		t.Fatalf("rollback %+v", back)
	}
	c.call(t, "POST", "admin/routing/versions/"+second.VersionID.String()+"/publish", admin, body{"otp": next()}, 409)
	versions := decode[[]nodes.VersionView](t, c.call(t, "GET", "admin/routing/policies/"+global.String()+"/versions", admin, nil, 200))
	if len(versions) != 3 || len(versions[0].Rules) != 3 || versions[0].Digest != back.Digest {
		t.Fatalf("versions %+v", versions)
	}
	if n := len(decode[[]any](t, c.call(t, "GET", "admin/routing/policies", admin, nil, 200))); n != 2 {
		t.Fatalf("%d policies", n)
	}
	var audits int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action LIKE 'routing.%' OR action LIKE 'node.%' OR action LIKE 'group.member%'").Scan(&audits))
	if audits < 15 {
		t.Fatalf("%d audit rows", audits)
	}
	reset()

	// 流量：连续结算、缺口暂存、补报、重复、冲突、回退、计数器重启和倍率。
	epoch := auth.ID{Bytes: [16]byte{1}, Valid: true}
	now := time.Now().UTC().Truncate(time.Millisecond)
	report := func(seq int64, up, down string, at time.Time) body {
		return body{"subscription_id": sub, "epoch": epoch, "sequence": seq, "measured_at": at, "upload_total": up, "download_total": down}
	}
	send := func(token string, status int, reports ...body) []nodes.Outcome {
		t.Helper()
		return decode[[]nodes.Outcome](t, node(token, "POST", "traffic", body{"reports": reports}, status))
	}
	expect := func(out []nodes.Outcome, want ...string) {
		t.Helper()
		for i, w := range want {
			if out[i].Status != w {
				t.Fatalf("outcome %d = %+v, want %s (all %+v)", i, out[i], w, out)
			}
		}
	}
	used := func() (n int64) {
		requireOK(t, c.pool.QueryRow(ctx, "SELECT used_bytes FROM traffic_periods WHERE subscription_id=$1", sub).Scan(&n))
		return n
	}
	node(hk.Token, "POST", "traffic", body{"reports": []body{}}, 400)
	expect(send(hk.Token, 200, report(0, "10", "10", now)), "settled")
	expect(send(hk.Token, 200, report(2, "40", "40", now), report(3, "50", "40", now)), "buffered", "buffered")
	if u := used(); u != 30 {
		t.Fatalf("used %d after first report", u)
	}
	expect(send(hk.Token, 200, report(1, "20", "30", now)), "settled")
	expect(send(hk.Token, 200, report(3, "50", "40", now), report(3, "51", "40", now)), "duplicate", "rejected")
	expect(send(hk.Token, 200, report(4, "5", "5", now), report(5, "60", "45", now)), "anomaly", "settled")
	expect(send(hk.Token, 200, report(6, "1", "1", now.Add(time.Hour)), report(7, "1", "1", now.Add(-40*24*time.Hour))), "rejected", "rejected")
	// 首条 20 字节，序号 1 至 3 增量 70，序号 5 相对序号 3 增量 15，按 1.5 倍计费。
	if u := used(); u != 30+(40+30)*3/2+15*3/2 {
		t.Fatalf("used %d", u)
	}
	epoch = auth.ID{Bytes: [16]byte{2}, Valid: true}
	expect(send(hk.Token, 200, report(0, "4", "4", now)), "settled")
	expect(send(jp.Token, 200, report(0, "4", "4", now)), "rejected")
	var usage, rollup int64
	requireOK(t, c.pool.QueryRow(ctx, "SELECT (SELECT sum(charged_bytes) FROM traffic_usage WHERE subscription_id=$1),(SELECT sum(charged_bytes) FROM traffic_rollups WHERE subscription_id=$1)", sub).Scan(&usage, &rollup))
	if usage != used() || rollup != usage {
		t.Fatalf("usage %d rollup %d used %d", usage, rollup, used())
	}
	hours := decode[[]struct{ ChargedBytes string }](t, c.call(t, "GET", "subscriptions/"+sub.String()+"/usage", alice, nil, 200))
	if len(hours) != 1 {
		t.Fatalf("hourly usage %+v", hours)
	}
	_, bob := c.member(t, "bob@example.test")
	c.callWith(t, header, "GET", imports, bob, nil, 404)
	c.call(t, "GET", "subscriptions/"+sub.String()+"/usage", bob, nil, 404)

	// 并发上报同一订阅：结算按订阅串行，不重复计费。
	before := used()
	epoch = auth.ID{Bytes: [16]byte{3}, Valid: true}
	var wg sync.WaitGroup
	for i := range 8 {
		served := mustNode(t, c, hk.Token)
		wg.Go(func() {
			_, err := c.nodes.Traffic(ctx, served, []nodes.Report{traffic(sub, epoch, int64(i), int64(i+1)*10, now)})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if delta := used() - before; delta != 80*3/2 {
		t.Fatalf("concurrent settlement charged %d", delta)
	}

	// 超额后从节点用户列表消失。
	exec(t, c.pool, "UPDATE traffic_periods SET used_bytes=quota_bytes WHERE subscription_id='"+sub.String()+"'")
	if len(users(hk.Token)) != 0 {
		t.Fatal("over quota subscription still served")
	}

	// 心跳超时离线、分区预建、凭证轮换。
	exec(t, c.pool, "UPDATE nodes SET last_seen_at=now()-interval '5 minutes' WHERE name='jp-1'")
	requireOK(t, c.nodes.Sweep(ctx))
	var status string
	var parts int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT status FROM nodes WHERE name='jp-1'").Scan(&status))
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM pg_inherits WHERE inhparent='traffic_usage'::regclass").Scan(&parts))
	if status != "offline" || parts < 4 {
		t.Fatalf("status %s partitions %d", status, parts)
	}
	requireOK(t, c.nodes.Sweep(ctx))
	fresh := decode[nodes.Created](t, c.call(t, "POST", "admin/nodes/"+hk.ID.String()+"/credential", admin, body{"otp": next()}, 200))
	node(hk.Token, "POST", "heartbeat", body{"load_bps": 0, "connections": 0}, 401)
	node(fresh.Token, "POST", "heartbeat", body{"load_bps": 0, "connections": 0}, 200)

	// 令牌有效期按配置签发（默认 365 天）；心跳超时可配置：600 秒时 5 分钟未心跳仍在线，默认 120 秒则离线。
	var days float64
	requireOK(t, c.pool.QueryRow(ctx, "SELECT extract(epoch FROM expires_at-created_at)/86400 FROM node_credentials WHERE node_id=$1 AND revoked_at IS NULL", hk.ID).Scan(&days))
	if days < 364.99 || days > 365.01 {
		t.Fatalf("node token lifetime %.3f days", days)
	}
	exec(t, c.pool, "UPDATE nodes SET last_seen_at=now()-interval '5 minutes' WHERE name='hk-1'")
	requireOK(t, nodes.New(c.pool, nil, c.ring, nodes.Options{OfflineSeconds: 600}).Sweep(ctx))
	requireOK(t, c.pool.QueryRow(ctx, "SELECT status FROM nodes WHERE name='hk-1'").Scan(&status))
	if status != "online" {
		t.Fatalf("node offline before configured timeout: %s", status)
	}
	requireOK(t, c.nodes.Sweep(ctx))
	requireOK(t, c.pool.QueryRow(ctx, "SELECT status FROM nodes WHERE name='hk-1'").Scan(&status))
	if status != "offline" {
		t.Fatalf("node online after default timeout: %s", status)
	}
}

func traffic(sub, epoch auth.ID, seq, total int64, at time.Time) nodes.Report {
	r := nodes.Report{SubscriptionID: sub, Epoch: epoch, Sequence: seq, UploadTotal: total}
	r.MeasuredAt.Time, r.MeasuredAt.Valid = at, true
	return r
}

func mustNode(t *testing.T, c *client, token string) db.Node {
	n, err := c.nodes.Authenticate(t.Context(), "Node "+token)
	if err != nil {
		panic(err)
	}
	return n
}
