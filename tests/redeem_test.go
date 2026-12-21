//go:build integration

package tests

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/billing"
	"dtros.panel/backend/internal/ledger"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/redeem"
	"dtros.panel/backend/internal/subscription"
)

func TestRedeemAndReset(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	reset := func() { exec(t, c.pool, "DELETE FROM auth_limits") }

	publish := func(name string, extra body) plan.Published {
		b := body{"name": name, "description": "", "period": "month", "period_count": 1, "price": "1000", "currency": "USD",
			"quota_bytes": "1000", "device_limit": 2, "rate_bps": "0", "renewable": true, "upgradable": false, "reset_rule": "anniversary",
			"tier": 1, "group_ids": []auth.ID{}, "otp": next()}
		for k, v := range extra {
			b[k] = v
		}
		p := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, b, 200))
		c.call(t, "PATCH", "admin/plans/"+p.PlanID.String(), admin, body{"public": true, "sort_weight": 1, "stock": nil, "otp": next()}, 200)
		return p
	}
	c.call(t, "POST", "admin/plans", admin, body{"name": "Bad", "description": "", "period": "month", "period_count": 1, "price": "1000", "currency": "USD",
		"quota_bytes": "1000", "device_limit": 2, "rate_bps": "0", "renewable": true, "upgradable": false, "reset_rule": "anniversary",
		"tier": 1, "group_ids": []auth.ID{}, "reset_price": "-1", "otp": next()}, 400)
	pro := publish("Pro", body{"reset_price": "300"})
	basic := publish("Basic", nil)
	var catalog []struct {
		PlanID     auth.ID `json:"plan_id"`
		ResetPrice *int64  `json:"reset_price"`
	}
	requireOK(t, json.Unmarshal(c.call(t, "GET", "plans", "", nil, 200), &catalog))
	for _, p := range catalog {
		if (p.PlanID == pro.PlanID && (p.ResetPrice == nil || *p.ResetPrice != 300)) || (p.PlanID == basic.PlanID && p.ResetPrice != nil) {
			t.Fatalf("catalog reset price %+v", p)
		}
	}

	fund := func(user auth.ID, amount int64) {
		t.Helper()
		requireOK(t, pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
			_, err := ledger.Post(ctx, db.New(tx), ledger.Posting{Key: "test-fund:" + user.String() + ":" + time.Now().String(), Currency: "USD", Reason: "test",
				Lines: []ledger.Line{{User: user, Kind: "available", Amount: amount}, {Kind: "clearing", Amount: -amount}}})
			return err
		}))
	}
	buy := func(token string, version auth.ID, key string) auth.ID {
		t.Helper()
		reset()
		o := decode[subscription.Intent](t, c.callWith(t, idem(key), "POST", "orders", token, body{"kind": "purchase", "version_id": version}, 200))
		return decode[struct {
			SubscriptionID auth.ID `json:"subscription_id"`
		}](t, c.call(t, "POST", "orders/"+o.ID.String()+"/pay-balance", token, nil, 200)).SubscriptionID
	}
	wallet := func(token string) int64 {
		t.Helper()
		w := decode[[]billing.Balance](t, c.call(t, "GET", "wallet", token, nil, 200))
		if len(w) == 0 {
			return 0
		}
		return w[0].Available
	}
	aliceID, alice := c.member(t, "alice@example.test")
	fund(aliceID, 10000)
	subPro := buy(alice, pro.VersionID, "alice-pro")
	subBasic := buy(alice, basic.VersionID, "alice-basic")

	// 管理员批量生成：参数校验、只返回一次明文。
	now := time.Now().UTC()
	batch := func(b body, status int) redeem.Generated {
		t.Helper()
		full := body{"name": "batch", "kind": "balance", "amount": "500", "currency": "USD", "count": 1, "max_uses": 1,
			"starts_at": now.Add(-time.Hour), "ends_at": now.Add(24 * time.Hour), "otp": next()}
		for k, v := range b {
			if v == nil {
				delete(full, k)
			} else {
				full[k] = v
			}
		}
		raw := c.call(t, "POST", "admin/redeem-batches", admin, full, status)
		if status != 200 {
			return redeem.Generated{}
		}
		return decode[redeem.Generated](t, raw)
	}
	batch(body{"count": 1001}, 400)
	batch(body{"currency": nil}, 400)
	batch(body{"kind": "days", "amount": "30"}, 400)
	batch(body{"kind": "days", "amount": "3651", "currency": nil}, 400)
	batch(body{"ends_at": now.Add(-2 * time.Hour)}, 400)
	c.call(t, "POST", "admin/redeem-batches", alice, body{}, 401)
	// 只有营销权限而没有 redeem.manage 的管理员不能查看或生成，权限检查先于动态码。
	var marketing auth.ID
	requireOK(t, json.Unmarshal(c.call(t, "POST", "admin/roles", admin, body{"name": "marketing", "permissions": []string{"affiliate.manage"}, "otp": next()}, 200), &marketing))
	marketer, _ := c.staffAdmin(t, "marketer@example.test", marketing)
	c.call(t, "GET", "admin/redeem-batches", marketer, nil, 403)
	c.call(t, "POST", "admin/redeem-batches", marketer, body{"name": "x", "kind": "balance", "amount": "1", "currency": "USD", "count": 1, "max_uses": 1,
		"starts_at": now.Add(-time.Hour), "ends_at": now.Add(time.Hour), "otp": "000000"}, 403)
	cash := batch(body{"name": "cash", "count": 6}, 200)
	traffic := batch(body{"name": "traffic", "kind": "traffic", "amount": "2000", "currency": nil, "plan_id": pro.PlanID, "max_uses": 3}, 200)
	days := batch(body{"name": "days", "kind": "days", "amount": "30", "currency": nil}, 200)
	expired := batch(body{"name": "expired", "starts_at": now.Add(-2 * time.Hour), "ends_at": now.Add(-time.Hour)}, 200)
	stopped := batch(body{"name": "stopped"}, 200)
	c.call(t, "POST", "admin/redeem-batches/"+stopped.BatchID.String()+"/disable", admin, body{"otp": next()}, 200)
	c.call(t, "POST", "admin/redeem-batches/"+stopped.BatchID.String()+"/disable", admin, body{"otp": next()}, 404)
	if len(cash.Codes) != 6 || len(cash.Codes[0]) != 23 {
		t.Fatalf("generated %+v", cash)
	}

	// 明文不入库：库内只有 SHA-256 摘要与末 4 位，审计也不含明文。
	for _, code := range append(append([]string{}, cash.Codes...), traffic.Codes...) {
		plain, ok := redeem.Normalize(code)
		if !ok {
			t.Fatalf("generated code %q not normalizable", code)
		}
		sum := sha256.Sum256([]byte(plain))
		var found, leaked int
		requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM redeem_codes WHERE digest=$1 AND hint=$2", sum[:], plain[16:]).Scan(&found))
		requireOK(t, c.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM redeem_codes c WHERE c::text LIKE '%'||$1||'%')
 + (SELECT count(*) FROM redeem_batches b WHERE b::text LIKE '%'||$1||'%')
 + (SELECT count(*) FROM audit_events a WHERE a::text LIKE '%'||$1||'%')`, plain[:12]).Scan(&leaked))
		if found != 1 || leaked != 0 {
			t.Fatalf("code storage found=%d leaked=%d", found, leaked)
		}
	}
	batches := c.call(t, "GET", "admin/redeem-batches", admin, nil, 200)
	codes := c.call(t, "GET", "admin/redeem-batches/"+cash.BatchID.String()+"/codes", admin, nil, 200)
	if strings.Contains(string(batches)+string(codes), cash.Codes[0][:11]) || len(decode[[]redeem.CodeView](t, codes)) != 6 {
		t.Fatal("admin listing exposes plaintext or misses codes")
	}

	type refusal struct{ Code string }
	redeemAs := func(token, code string, sub auth.ID, status int) json.RawMessage {
		t.Helper()
		b := body{"code": code}
		if sub.Valid {
			b["subscription_id"] = sub
		}
		return c.call(t, "POST", "redeem", token, b, status)
	}
	reason := func(token, code string, sub auth.ID) string {
		t.Helper()
		b := body{"code": code}
		if sub.Valid {
			b["subscription_id"] = sub
		}
		w := c.request("POST", "redeem", token, b)
		var r refusal
		_ = json.Unmarshal(w.Body.Bytes(), &r)
		return r.Code
	}

	// 余额兑换：大小写与连字符不敏感，写入账本且凭证平衡；同一码不能再用。
	reset()
	before := wallet(alice)
	got := decode[redeem.Result](t, redeemAs(alice, " "+strings.ToLower(strings.ReplaceAll(cash.Codes[0], "-", ""))+" ", auth.ID{}, 200))
	if got.Kind != "balance" || got.Amount != 500 || wallet(alice) != before+500 {
		t.Fatalf("balance redeem %+v wallet %d", got, wallet(alice))
	}
	var unbalanced int
	requireOK(t, c.pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT t.id FROM ledger_transactions t JOIN ledger_entries e ON e.transaction_id=t.id
 WHERE t.reason='redeem' GROUP BY t.id HAVING sum(e.amount)<>0 OR count(*)<2) x`).Scan(&unbalanced))
	if unbalanced != 0 {
		t.Fatal("redeem posting unbalanced")
	}
	if r := reason(alice, cash.Codes[0], auth.ID{}); r != string(redeem.Exhausted) {
		t.Fatalf("reused single-use code: %q", r)
	}
	reset()
	redeemAs(alice, cash.Codes[1], subPro, 400)
	redeemAs(alice, "AAAAA-AAAAA-AAAAA-AAAAA", auth.ID{}, 404)
	redeemAs(alice, "short", auth.ID{}, 400)
	if r := reason(alice, expired.Codes[0], auth.ID{}); r != string(redeem.Expired) {
		t.Fatalf("expired code: %q", r)
	}
	reset()
	if r := reason(alice, stopped.Codes[0], auth.ID{}); r != string(redeem.Disabled) {
		t.Fatalf("disabled code: %q", r)
	}

	// 限流：每用户每分钟 5 次，失败也计数。
	reset()
	for range 5 {
		redeemAs(alice, "AAAAA-AAAAA-AAAAA-AAAAA", auth.ID{}, 404)
	}
	redeemAs(alice, cash.Codes[1], auth.ID{}, 429)
	reset()

	// 并发兑换同一个单次码：只成功一次，其余为已用尽，余额只增加一次。
	type racer struct {
		id    auth.ID
		token string
	}
	var racers []racer
	for _, email := range []string{"r1@example.test", "r2@example.test", "r3@example.test", "r4@example.test", "r5@example.test"} {
		id, token := c.member(t, email)
		racers = append(racers, racer{id, token})
	}
	reset()
	var wg sync.WaitGroup
	codesSeen := make([]int, len(racers))
	for i, r := range racers {
		wg.Go(func() {
			codesSeen[i] = c.request("POST", "redeem", r.token, body{"code": cash.Codes[2]}).Code
		})
	}
	wg.Wait()
	wins := 0
	for _, s := range codesSeen {
		if s == 200 {
			wins++
		} else if s != 409 {
			t.Fatalf("concurrent redeem status %v", codesSeen)
		}
	}
	var uses int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT uses FROM redeem_codes WHERE hint=$1", strings.ReplaceAll(cash.Codes[2], "-", "")[16:]).Scan(&uses))
	if wins != 1 || uses != 1 {
		t.Fatalf("concurrent single-use redeem wins=%d uses=%d", wins, uses)
	}
	// 同一用户并发兑换多次码：只成功一次，第二次为已兑换。
	reset()
	statuses := make([]int, 4)
	for i := range statuses {
		wg.Go(func() {
			statuses[i] = c.request("POST", "redeem", alice, body{"code": traffic.Codes[0], "subscription_id": subPro}).Code
		})
	}
	wg.Wait()
	ok := 0
	for _, s := range statuses {
		if s == 200 {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("same user concurrent redeem statuses %v", statuses)
	}
	reset()
	if r := reason(alice, traffic.Codes[0], subPro); r != string(redeem.Used) {
		t.Fatalf("same user redeemed twice: %q", r)
	}

	// 流量兑换：叠加到当期；限定套餐不符时不可用。
	var bonus, quota, used int64
	requireOK(t, c.pool.QueryRow(ctx, "SELECT quota_bytes,bonus_bytes,used_bytes FROM traffic_periods WHERE subscription_id=$1 AND ends_at>now()", subPro).Scan(&quota, &bonus, &used))
	if bonus != 2000 {
		t.Fatalf("traffic redeem bonus %d", bonus)
	}
	bobID, bob := c.member(t, "bob@example.test")
	fund(bobID, 5000)
	bobBasic := buy(bob, basic.VersionID, "bob-basic")
	reset()
	if r := reason(bob, traffic.Codes[0], bobBasic); r != string(redeem.Ineligible) {
		t.Fatalf("plan-restricted code on other plan: %q", r)
	}
	reset()
	redeemAs(bob, traffic.Codes[0], subPro, 404)
	redeemAs(bob, traffic.Codes[0], auth.ID{}, 400)

	// 时长兑换：到期时间延长 30 天并记订阅事件。
	var oldExpiry, newExpiry time.Time
	requireOK(t, c.pool.QueryRow(ctx, "SELECT expires_at FROM subscriptions WHERE id=$1", subBasic).Scan(&oldExpiry))
	reset()
	redeemAs(alice, days.Codes[0], subBasic, 200)
	var events int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT expires_at,(SELECT count(*) FROM subscription_events WHERE subscription_id=$1 AND reason='redeem:days') FROM subscriptions WHERE id=$1", subBasic).Scan(&newExpiry, &events))
	if newExpiry.Sub(oldExpiry) != 30*24*time.Hour || events != 1 {
		t.Fatalf("days redeem %s -> %s events %d", oldExpiry, newExpiry, events)
	}
	var redemptions int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM redemptions").Scan(&redemptions))
	if redemptions != 4 {
		t.Fatalf("redemptions %d", redemptions)
	}
	if _, err := c.pool.Exec(ctx, "DELETE FROM redemptions"); err == nil {
		t.Fatal("redemptions are mutable")
	}

	// 手动重置流量：不允许的套餐 409；未用流量时 409；有用量时扣款并开新周期，未用完的叠加流量保留。
	reset()
	c.call(t, "POST", "subscriptions/"+subBasic.String()+"/reset", alice, nil, 409)
	c.call(t, "POST", "subscriptions/"+subPro.String()+"/reset", alice, nil, 409)
	c.call(t, "POST", "subscriptions/"+subPro.String()+"/reset", bob, nil, 404)
	exec(t, c.pool, "UPDATE traffic_periods SET used_bytes=1500 WHERE subscription_id='"+subPro.String()+"' AND ends_at>now()")
	before = wallet(alice)
	reset()
	res := decode[subscription.ResetResult](t, c.call(t, "POST", "subscriptions/"+subPro.String()+"/reset", alice, nil, 200))
	if res.Charged != 300 || res.Currency != "USD" || wallet(alice) != before-300 {
		t.Fatalf("reset %+v wallet %d -> %d", res, before, wallet(alice))
	}
	var periods int
	var oldEnd, newStart time.Time
	requireOK(t, c.pool.QueryRow(ctx, `SELECT count(*),max(ends_at) FILTER (WHERE id<>$2),max(starts_at) FROM traffic_periods WHERE subscription_id=$1`, subPro, res.PeriodID).Scan(&periods, &oldEnd, &newStart))
	requireOK(t, c.pool.QueryRow(ctx, "SELECT quota_bytes,bonus_bytes,used_bytes FROM traffic_periods WHERE id=$1", res.PeriodID).Scan(&quota, &bonus, &used))
	if periods != 2 || !oldEnd.Equal(newStart) || quota != 1000 || bonus != 1500 || used != 0 {
		t.Fatalf("reset period count=%d old end %s new start %s quota=%d bonus=%d used=%d", periods, oldEnd, newStart, quota, bonus, used)
	}
	c.call(t, "POST", "subscriptions/"+subPro.String()+"/reset", alice, nil, 409)
	// 余额不足：整体回滚，周期不变。
	daveID, dave := c.member(t, "dave@example.test")
	fund(daveID, 1000)
	davePro := buy(dave, pro.VersionID, "dave-pro")
	exec(t, c.pool, "UPDATE traffic_periods SET used_bytes=10 WHERE subscription_id='"+davePro.String()+"'")
	reset()
	c.call(t, "POST", "subscriptions/"+davePro.String()+"/reset", dave, nil, 409)
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*),max(used_bytes) FROM traffic_periods WHERE subscription_id=$1", davePro).Scan(&periods, &used))
	if periods != 1 || used != 10 {
		t.Fatalf("failed reset changed periods: %d used %d", periods, used)
	}
	var redeemed int64
	for _, b := range decode[[]redeem.Batch](t, c.call(t, "GET", "admin/redeem-batches", admin, nil, 200)) {
		if b.ID == cash.BatchID {
			redeemed = b.Redeemed
		}
	}
	if redeemed != 2 {
		t.Fatalf("cash batch redeemed %d", redeemed)
	}
}
