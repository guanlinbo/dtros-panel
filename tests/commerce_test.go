//go:build integration

package tests

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/subscription"
)

// owner 创建拥有全部权限的管理员，返回访问令牌与每次取新动态码的函数。
func (c *client) owner(t *testing.T) (string, func() string) {
	t.Helper()
	raw := make([]byte, 20)
	rand.Read(raw)
	secret := base32.StdEncoding.EncodeToString(raw)
	email, password := "owner@example.test", rand.Text()
	_, err := c.service.ProvisionAdmin(t.Context(), auth.Provision{Email: email, Password: password, Secret: secret, OTP: otpCode(t, secret, -1)})
	requireOK(t, err)
	var tokens auth.Tokens
	requireOK(t, json.Unmarshal(c.call(t, "POST", "admin/auth/login", "", body{"email": email, "password": password, "otp": otpCode(t, secret, 0)}, 200), &tokens))
	// 仅测试库回拨上次动态码窗口，避免等待真实时钟。
	return tokens.Access, func() string {
		exec(t, c.pool, "UPDATE admins SET last_totp_step=-1")
		exec(t, c.pool, "DELETE FROM auth_limits")
		return otpCode(t, secret, 0)
	}
}

func (c *client) member(t *testing.T, email string) (auth.ID, string) {
	t.Helper()
	pw := rand.Text()
	c.register(t, email, pw)
	var id auth.ID
	requireOK(t, c.pool.QueryRow(t.Context(), "SELECT id FROM users WHERE email=$1", email).Scan(&id))
	return id, c.login(t, email, pw, "").Access
}

type view struct {
	ID        auth.ID `json:"id"`
	VersionID auth.ID `json:"version_id"`
	State     string  `json:"state"`
	ExpiresAt *string `json:"expires_at"`
	Quota     string  `json:"quota_bytes"`
	Bonus     string  `json:"bonus_bytes"`
	Remaining string  `json:"remaining_bytes"`
	HasKey    bool    `json:"has_key"`
}

func decode[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var v T
	requireOK(t, json.Unmarshal(raw, &v))
	return v
}

func TestCommerce(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)

	group := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/node-groups", admin, body{"name": "asia", "otp": next()}, 200)).ID
	exec(t, c.pool, "INSERT INTO nodes(name,region,tags,endpoint,api_version,status) VALUES ('hk-1','HK','{}','hk-1.example.test:443',1,'online'),('hk-2','HK','{}','hk-2.example.test:443',1,'offline')")
	exec(t, c.pool, "INSERT INTO node_members(node_id,group_id) SELECT id,'"+group.String()+"' FROM nodes")

	spec := func(name, period string, count int, price string, tier int, groups []auth.ID) body {
		renewable := period == "month"
		reset := "anniversary"
		if period != "month" {
			reset = "none"
		}
		return body{"name": name, "description": "", "period": period, "period_count": count, "price": price, "currency": "USD",
			"quota_bytes": "1000", "device_limit": 1, "rate_bps": "0", "renewable": renewable, "upgradable": period == "month",
			"reset_rule": reset, "tier": tier, "group_ids": groups}
	}
	publish := func(b body) plan.Published {
		b["otp"] = next()
		return decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, b, 200))
	}
	show := func(id auth.ID, stock any) {
		c.call(t, "PATCH", "admin/plans/"+id.String(), admin, body{"public": true, "sort_weight": 1, "stock": stock, "otp": next()}, 200)
	}

	// 参数校验和动态码。
	bad := spec("Bad", "trial", 1, "5", 0, nil)
	bad["otp"] = next()
	c.call(t, "POST", "admin/plans", admin, bad, 400)
	c.call(t, "POST", "admin/plans", admin, spec("NoOTP", "month", 1, "1000", 1, nil), 400)
	wrong := spec("WrongOTP", "month", 1, "1000", 1, nil)
	wrong["otp"] = "000000"
	c.call(t, "POST", "admin/plans", admin, wrong, 401)
	c.call(t, "PATCH", "admin/plans/not-a-uuid", admin, body{"public": true, "sort_weight": 1, "otp": next()}, 400)
	c.call(t, "PATCH", "admin/plans/"+group.String(), admin, body{"public": true, "sort_weight": 1, "otp": next()}, 404)

	trial := publish(spec("Trial", "trial", 3, "0", 0, []auth.ID{group}))
	show(trial.PlanID, 1)
	pro1 := publish(spec("Pro", "month", 1, "1000", 1, []auth.ID{group}))
	show(pro1.PlanID, nil)
	pack := publish(spec("Pack", "pack", 0, "100", 0, nil))
	show(pack.PlanID, nil)
	maxPlan := publish(spec("Max", "month", 1, "2000", 2, []auth.ID{group}))
	show(maxPlan.PlanID, nil)
	hidden := publish(spec("Hidden", "month", 1, "500", 1, nil))

	// 新版本乐观锁。旧版本的节点组快照封存，不能追加。
	stale := spec("Pro", "month", 1, "1200", 1, nil)
	stale["plan_id"], stale["expected_revision"], stale["otp"] = pro1.PlanID, 0, next()
	c.call(t, "POST", "admin/plans", admin, stale, 400)
	stale["expected_revision"], stale["otp"] = 2, next()
	c.call(t, "POST", "admin/plans", admin, stale, 409)
	stale["expected_revision"] = 1
	pro2 := publish(stale)
	if pro2.Revision != 2 || pro2.PlanID != pro1.PlanID {
		t.Fatalf("unexpected revision %+v", pro2)
	}
	reject(t, c.pool, "23514", "INSERT INTO plan_groups(version_id,group_id) VALUES ('"+pro1.VersionID.String()+"','"+group.String()+"')")

	catalog := decode[[]struct {
		VersionID auth.ID `json:"version_id"`
		Price     string  `json:"price"`
	}](t, c.call(t, "GET", "plans", "", nil, 200))
	if len(catalog) != 4 {
		t.Fatalf("public catalog has %d plans", len(catalog))
	}
	for _, p := range catalog {
		if p.VersionID == pro1.VersionID || p.VersionID == hidden.VersionID {
			t.Fatal("catalog exposes stale or hidden version")
		}
	}
	if n := len(decode[[]any](t, c.call(t, "GET", "admin/plans", admin, nil, 200))); n != 5 {
		t.Fatalf("admin catalog has %d plans", n)
	}
	if n := len(decode[[]any](t, c.call(t, "GET", "admin/plans/"+pro1.PlanID.String()+"/versions", admin, nil, 200))); n != 2 {
		t.Fatalf("history has %d versions", n)
	}

	aliceID, alice := c.member(t, "alice@example.test")
	_, bob := c.member(t, "bob@example.test")
	c.call(t, "GET", "admin/plans", alice, nil, 401)
	c.call(t, "GET", "subscriptions", admin, nil, 401)

	// 试用并发领取只成功一次，重复请求返回原订阅。库存为 1，第二个用户售罄。
	ids := make(chan auth.ID, 8)
	var wg sync.WaitGroup
	for range cap(ids) {
		wg.Go(func() {
			id, err := c.subs.Trial(ctx, aliceID, trial.VersionID)
			if err != nil {
				t.Error(err)
			}
			ids <- id
		})
	}
	wg.Wait()
	close(ids)
	first := <-ids
	for id := range ids {
		if id != first {
			t.Fatal("concurrent trial produced different subscriptions")
		}
	}
	var claims, subs int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM trial_claims),(SELECT count(*) FROM subscriptions)").Scan(&claims, &subs))
	if claims != 1 || subs != 1 {
		t.Fatalf("claims %d subscriptions %d", claims, subs)
	}
	again := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "subscriptions/trial", alice, body{"version_id": trial.VersionID}, 200))
	if again.ID != first {
		t.Fatal("trial replay changed subscription")
	}
	c.call(t, "POST", "subscriptions/trial", bob, body{"version_id": trial.VersionID}, 409)
	c.call(t, "POST", "subscriptions/trial", bob, body{"version_id": pro2.VersionID}, 400)

	sub := "subscriptions/" + first.String()
	// 跨账户访问一律 404，不泄露订阅是否存在。
	c.call(t, "GET", sub, bob, nil, 404)
	c.call(t, "POST", sub+"/state", bob, body{"action": "pause"}, 404)
	c.call(t, "POST", sub+"/key", bob, body{"rotate": true}, 404)
	c.call(t, "GET", sub+"/history?kind=events", bob, nil, 404)
	c.callWith(t, http.Header{"Idempotency-Key": {"bob-steals-pack"}}, "POST", "orders", bob, body{"kind": "pack", "version_id": pack.VersionID, "subscription_id": first}, 404)

	key := decode[struct{ Key string }](t, c.call(t, "POST", sub+"/key", alice, body{"rotate": true}, 200)).Key
	feed := func(key, device string, status int) json.RawMessage {
		t.Helper()
		return c.callWith(t, http.Header{"X-Subscription-Key": {key}, "X-Device-Id": {device}}, "GET", "subscription/feed?format=json", "", nil, status)
	}
	phone, laptop := "phone-0123456789ab", "laptop-0123456789a"
	out := decode[struct {
		Credential string
		Nodes      []struct{ Endpoint string }
	}](t, feed(key, phone, 200))
	if len(out.Nodes) != 1 || out.Nodes[0].Endpoint != "hk-1.example.test:443" || len(out.Credential) != 43 {
		t.Fatalf("feed returned %+v", out)
	}
	feed(key, phone, 200)
	feed(key, laptop, 401)
	feed(strings.Repeat("A", 43), phone, 401)
	feed(key, "short", 400)
	devices := decode[[]struct{ ID auth.ID }](t, c.call(t, "GET", sub+"/history?kind=devices", alice, nil, 200))
	if len(devices) != 1 {
		t.Fatalf("%d devices", len(devices))
	}
	namePath := sub + "/devices/" + devices[0].ID.String()
	c.call(t, "PATCH", namePath, bob, body{"device_label": "Home"}, 404)
	c.call(t, "PATCH", namePath, alice, body{"device_label": strings.Repeat("设", 34)}, 400)
	c.call(t, "PATCH", namePath, alice, body{"device_label": "平板"}, 200)
	if !strings.Contains(string(c.call(t, "GET", sub+"/history?kind=devices", alice, nil, 200)), "平板") {
		t.Fatal("subscription device not renamed")
	}
	c.call(t, "POST", sub+"/devices/revoke", alice, body{"device_id": devices[0].ID}, 200)
	c.call(t, "PATCH", namePath, alice, body{"device_label": "Phone"}, 404)
	exec(t, c.pool, "DELETE FROM auth_limits")
	c.call(t, "POST", sub+"/devices/revoke", alice, body{"device_id": devices[0].ID}, 404)
	feed(key, phone, 401)
	feed(key, laptop, 200)

	c.call(t, "POST", sub+"/state", alice, body{"action": "pause"}, 200)
	feed(key, laptop, 401)
	c.call(t, "POST", sub+"/state", alice, body{"action": "pause"}, 409)
	c.call(t, "POST", sub+"/state", alice, body{"action": "resume"}, 200)
	feed(key, laptop, 200)
	c.call(t, "POST", sub+"/state", alice, body{"action": "auto_on"}, 409)
	c.call(t, "POST", sub+"/state", alice, body{"action": "explode"}, 400)
	rotated := decode[struct{ Key string }](t, c.call(t, "POST", sub+"/key", alice, body{"rotate": true}, 200)).Key
	feed(key, laptop, 401)
	feed(rotated, laptop, 200)
	access := decode[[]struct{ Success bool }](t, c.call(t, "GET", sub+"/history?kind=access", alice, nil, 200))
	failed := 0
	for _, a := range access {
		if !a.Success {
			failed++
		}
	}
	if len(access) != 9 || failed != 4 {
		t.Fatalf("access log %d entries, %d failed", len(access), failed)
	}
	c.call(t, "GET", sub+"/history?kind=secrets", alice, nil, 400)
	exec(t, c.pool, "DELETE FROM auth_limits")

	// 到期瞬间不可再访问。读取按数据库时间判断，不等待 Worker。
	exec(t, c.pool, "UPDATE subscriptions SET starts_at=clock_timestamp()-interval '1 day',expires_at=clock_timestamp() WHERE id='"+first.String()+"'")
	feed(rotated, laptop, 401)
	if v := decode[view](t, c.call(t, "GET", sub, alice, nil, 200)); v.State != "expired" {
		t.Fatalf("detail state %s", v.State)
	}
	c.call(t, "POST", sub+"/state", alice, body{"action": "pause"}, 409)
	requireOK(t, c.subs.Sweep(ctx))
	var state string
	requireOK(t, c.pool.QueryRow(ctx, "SELECT s.state FROM subscriptions s WHERE id=$1 AND EXISTS(SELECT FROM subscription_events e WHERE e.subscription_id=s.id AND e.reason='deadline')", first).Scan(&state))
	if state != "expired" {
		t.Fatal(state)
	}
	c.call(t, "POST", sub+"/state", alice, body{"action": "revoke"}, 200)
	c.call(t, "POST", sub+"/state", alice, body{"action": "revoke"}, 409)

	// 付费意图。幂等键重放返回同一订单，载荷不同则冲突。
	order := func(access, key string, b body, status int) subscription.Intent {
		t.Helper()
		raw := c.callWith(t, http.Header{"Idempotency-Key": {key}}, "POST", "orders", access, b, status)
		if status != 200 {
			return subscription.Intent{}
		}
		return decode[subscription.Intent](t, raw)
	}
	buy := body{"kind": "purchase", "version_id": pro2.VersionID}
	intent := order(alice, "alice-order-1", buy, 200)
	if intent.State != "pending" || intent.Amount != 1200 || intent.Currency != "USD" {
		t.Fatalf("intent %+v", intent)
	}
	if replay := order(alice, "alice-order-1", buy, 200); replay.ID != intent.ID {
		t.Fatal("idempotent replay created a new order")
	}
	order(alice, "alice-order-1", body{"kind": "purchase", "version_id": maxPlan.VersionID}, 409)
	order(alice, "short", buy, 400)
	order(alice, "alice-order-2", body{"kind": "purchase", "version_id": pro1.VersionID}, 409)
	order(alice, "alice-order-3", body{"kind": "purchase", "version_id": hidden.VersionID}, 409)
	order(alice, "alice-order-4", body{"kind": "purchase", "version_id": trial.VersionID}, 409)
	order(alice, "alice-order-5", body{"kind": "renew", "version_id": pro2.VersionID}, 400)
	if replay := order(bob, "alice-order-1", buy, 200); replay.ID == intent.ID {
		t.Fatal("idempotency key leaked across users")
	}
	exec(t, c.pool, "DELETE FROM auth_limits")

	var channel auth.ID
	requireOK(t, c.pool.QueryRow(ctx, "INSERT INTO payment_channels(name,provider,secret_ref,fee_bps) VALUES ('fixture','mock','none',0) RETURNING id").Scan(&channel))
	// 测试夹具直接写入成功支付，仅用于验证履约入口。真实收款在 Phase 5 接入。
	pay := func(id auth.ID, amount int64) {
		t.Helper()
		_, err := c.pool.Exec(ctx, "UPDATE orders SET state='paid' WHERE id=$1", id)
		requireOK(t, err)
		_, err = c.pool.Exec(ctx, "INSERT INTO payments(order_id,channel_id,amount,currency,fee,state) VALUES ($1,$2,$3,'USD',0,'succeeded')", id, channel, amount)
		requireOK(t, err)
	}
	fulfil := func(id auth.ID) (auth.ID, error) {
		var out auth.ID
		err := pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
			var err error
			out, err = subscription.ApplyPaid(ctx, tx, id)
			return err
		})
		return out, err
	}
	if _, err := fulfil(intent.ID); !errors.Is(err, auth.Conflict) {
		t.Fatalf("unpaid order fulfilled: %v", err)
	}
	pay(intent.ID, 1199)
	if _, err := fulfil(intent.ID); !errors.Is(err, auth.Conflict) {
		t.Fatalf("underpaid order fulfilled: %v", err)
	}
	exec(t, c.pool, "UPDATE payments SET amount=1200 WHERE order_id='"+intent.ID.String()+"'")
	results := make(chan auth.ID, 8)
	for range cap(results) {
		wg.Go(func() {
			id, err := fulfil(intent.ID)
			if err != nil {
				t.Error(err)
			}
			results <- id
		})
	}
	wg.Wait()
	close(results)
	bought := <-results
	for id := range results {
		if id != bought {
			t.Fatal("concurrent fulfilment produced different subscriptions")
		}
	}
	var fulfilments int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM fulfillments WHERE order_id=$1", intent.ID).Scan(&fulfilments))
	if fulfilments != 1 {
		t.Fatalf("%d fulfilments", fulfilments)
	}
	paid := "subscriptions/" + bought.String()
	before := decode[view](t, c.call(t, "GET", paid, alice, nil, 200))
	if before.State != "active" || before.VersionID != pro2.VersionID || before.ExpiresAt == nil {
		t.Fatalf("purchased %+v", before)
	}

	// 续费保持原版本并顺延，即使目录已下架。
	c.call(t, "PATCH", "admin/plans/"+pro2.PlanID.String(), admin, body{"public": false, "sort_weight": 1, "otp": next()}, 200)
	renew := order(alice, "alice-renew-1", body{"kind": "renew", "version_id": pro2.VersionID, "subscription_id": bought}, 200)
	order(alice, "alice-renew-2", body{"kind": "renew", "version_id": maxPlan.VersionID, "subscription_id": bought}, 409)
	pay(renew.ID, 1200)
	if _, err := fulfil(renew.ID); err != nil {
		t.Fatal(err)
	}
	renewed := decode[view](t, c.call(t, "GET", paid, alice, nil, 200))
	if renewed.ExpiresAt == nil || *renewed.ExpiresAt <= *before.ExpiresAt || renewed.VersionID != pro2.VersionID {
		t.Fatalf("renewal %+v -> %+v", before, renewed)
	}

	// 流量包增加当期余额。
	bonus := order(alice, "alice-pack-1", body{"kind": "pack", "version_id": pack.VersionID, "subscription_id": bought}, 200)
	pay(bonus.ID, 100)
	if _, err := fulfil(bonus.ID); err != nil {
		t.Fatal(err)
	}
	if v := decode[view](t, c.call(t, "GET", paid, alice, nil, 200)); v.Bonus != "1000" || v.Remaining != "2000" {
		t.Fatalf("pack %+v", v)
	}
	exec(t, c.pool, "DELETE FROM auth_limits")

	// 换档按 tier 判定方向，新档全周期重新起算，流量周期重建。
	order(alice, "alice-down-1", body{"kind": "downgrade", "version_id": maxPlan.VersionID, "subscription_id": bought}, 409)
	up := order(alice, "alice-up-1", body{"kind": "upgrade", "version_id": maxPlan.VersionID, "subscription_id": bought}, 200)
	// 下单后撤销原订阅，履约时重新校验状态。
	pay(up.ID, 2000)
	exec(t, c.pool, "UPDATE subscriptions SET state='paused' WHERE id='"+bought.String()+"'")
	if _, err := fulfil(up.ID); !errors.Is(err, auth.Conflict) {
		t.Fatalf("upgrade of paused subscription: %v", err)
	}
	exec(t, c.pool, "UPDATE subscriptions SET state='active' WHERE id='"+bought.String()+"'")
	if _, err := fulfil(up.ID); err != nil {
		t.Fatal(err)
	}
	upgraded := decode[view](t, c.call(t, "GET", paid, alice, nil, 200))
	if upgraded.VersionID != maxPlan.VersionID || upgraded.Bonus != "0" || upgraded.Remaining != "1000" {
		t.Fatalf("upgrade %+v", upgraded)
	}
	var periods int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM traffic_periods WHERE subscription_id=$1 AND (ends_at IS NULL OR ends_at>clock_timestamp())", bought).Scan(&periods))
	if periods != 1 {
		t.Fatalf("%d open traffic periods", periods)
	}
	events := decode[[]struct{ Reason string }](t, c.call(t, "GET", paid+"/history?kind=events", alice, nil, 200))
	if len(events) != 4 || events[0].Reason != "upgrade" || events[3].Reason != "purchase" {
		t.Fatalf("events %+v", events)
	}

	// 过期的待支付意图由 Worker 清理。
	exec(t, c.pool, "UPDATE orders SET created_at=clock_timestamp()-interval '1 hour',expires_at=clock_timestamp()-interval '1 second' WHERE state='pending'")
	requireOK(t, c.subs.Sweep(context.WithoutCancel(ctx)))
	var pending int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM orders WHERE state='pending'").Scan(&pending))
	if pending != 0 {
		t.Fatalf("%d pending intents", pending)
	}
}
