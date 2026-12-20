//go:build integration

package tests

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/ledger"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/promotion"
	"dtros.panel/backend/internal/subscription"
)

func idem(key string) http.Header { return http.Header{"Idempotency-Key": {key}} }

func TestPromotion(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	reset := func() { exec(t, c.pool, "DELETE FROM auth_limits") }

	publish := func(name string) plan.Published {
		p := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, body{"name": name, "description": "", "period": "month", "period_count": 1, "price": "1000", "currency": "USD",
			"quota_bytes": "1000", "device_limit": 2, "rate_bps": "0", "renewable": true, "upgradable": false, "reset_rule": "anniversary", "tier": 1, "group_ids": []auth.ID{}, "otp": next()}, 200))
		c.call(t, "PATCH", "admin/plans/"+p.PlanID.String(), admin, body{"public": true, "sort_weight": 1, "stock": nil, "otp": next()}, 200)
		return p
	}
	pro, other := publish("Pro"), publish("Other")
	now := time.Now().UTC()
	coupon := func(b body, status int) auth.ID {
		t.Helper()
		full := body{"kind": "percent", "value": "1000", "currency": "USD", "minimum": "0", "new_only": false, "user_limit": 1,
			"starts_at": now.Add(-time.Hour), "ends_at": now.Add(24 * time.Hour), "otp": next()}
		for k, v := range b {
			full[k] = v
		}
		if status != 200 {
			c.call(t, "POST", "admin/coupons", admin, full, status)
			return auth.ID{}
		}
		return decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/coupons", admin, full, 200)).ID
	}
	coupon(body{"code": "lower"}, 400)
	coupon(body{"code": "BIGVALUE", "value": "10001"}, 400)
	coupon(body{"code": "BACKWARD", "ends_at": now.Add(-2 * time.Hour)}, 400)
	coupon(body{"code": "WELCOME10", "total_limit": 5}, 200)
	coupon(body{"code": "WELCOME10"}, 409)
	coupon(body{"code": "FIXED", "kind": "fixed", "value": "2000", "user_limit": 2}, 200)
	coupon(body{"code": "NEWONLY", "value": "5000", "new_only": true}, 200)
	coupon(body{"code": "OTHERPLAN", "plan_id": other.PlanID}, 200)
	coupon(body{"code": "EUROS", "kind": "fixed", "value": "100", "currency": "EUR"}, 200)
	coupon(body{"code": "MINIMUM", "minimum": "5000"}, 200)
	coupon(body{"code": "LATER", "starts_at": now.Add(time.Hour)}, 200)
	stop := coupon(body{"code": "STOPPED"}, 200)
	c.call(t, "POST", "admin/coupons/"+stop.String()+"/disable", admin, body{"otp": next()}, 200)
	c.call(t, "POST", "admin/coupons/"+stop.String()+"/disable", admin, body{"otp": next()}, 404)

	// 邀请注册与返佣基点。
	aliceID, alice := c.member(t, "alice@example.test")
	invite := decode[promotion.Invite](t, c.call(t, "POST", "invites", alice, nil, 200))
	if invite.FirstBps != 2000 || invite.RenewBps != 500 || len(invite.Code) != 12 {
		t.Fatalf("invite %+v", invite)
	}
	pw := "correct horse battery staple"
	code := c.code(t, "bob@example.test", "register", "")
	c.call(t, "POST", "auth/register", "", body{"email": "bob@example.test", "password": pw, "code": code, "invite": invite.Code}, 200)
	bob := c.login(t, "bob@example.test", pw, "").Access
	var bobID auth.ID
	requireOK(t, c.pool.QueryRow(ctx, "SELECT id FROM users WHERE email='bob@example.test'").Scan(&bobID))
	carolID, carol := c.member(t, "carol@example.test")
	if got := decode[[]promotion.Invite](t, c.call(t, "GET", "invites", alice, nil, 200)); len(got) != 1 || got[0].Referrals != 1 {
		t.Fatalf("invites %+v", got)
	}

	fund := func(user auth.ID, amount int64) {
		t.Helper()
		requireOK(t, pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
			_, err := ledger.Post(ctx, db.New(tx), ledger.Posting{Key: "test-fund:" + user.String() + ":" + time.Now().String(), Currency: "USD", Reason: "test",
				Lines: []ledger.Line{{User: user, Kind: "available", Amount: amount}, {Kind: "clearing", Amount: -amount}}})
			return err
		}))
	}
	fund(bobID, 100000)
	fund(carolID, 100000)
	order := func(token, key string, b body, status int) subscription.Intent {
		t.Helper()
		reset()
		raw := c.callWith(t, idem(key), "POST", "orders", token, b, status)
		if status != 200 {
			return subscription.Intent{}
		}
		return decode[subscription.Intent](t, raw)
	}
	buy := func(coupon string) body {
		b := body{"kind": "purchase", "version_id": pro.VersionID}
		if coupon != "" {
			b["coupon"] = coupon
		}
		return b
	}
	pay := func(token string, o subscription.Intent) auth.ID {
		t.Helper()
		reset()
		return decode[struct {
			SubscriptionID auth.ID `json:"subscription_id"`
		}](t, c.call(t, "POST", "orders/"+o.ID.String()+"/pay-balance", token, nil, 200)).SubscriptionID
	}

	// 不适用的券统一 409。
	for _, code := range []string{"OTHERPLAN", "EUROS", "MINIMUM", "LATER", "STOPPED", "NOPE", "x"} {
		order(bob, "bob-bad-"+code, buy(code), 409)
	}
	first := order(bob, "bob-first", buy(" welcome10 "), 200)
	if first.Discount != 100 || first.Amount != 900 {
		t.Fatalf("discount %+v", first)
	}
	if again := order(bob, "bob-first", buy(" welcome10 "), 200); again.ID != first.ID {
		t.Fatal("checkout replay created a new order")
	}
	order(bob, "bob-first", buy("FIXED"), 409)
	order(bob, "bob-first", buy(""), 409)
	sub := pay(bob, first)
	var use string
	requireOK(t, c.pool.QueryRow(ctx, "SELECT state FROM coupon_uses WHERE order_id=$1", first.ID).Scan(&use))
	if use != "used" {
		t.Fatalf("coupon use %s", use)
	}
	order(bob, "bob-again", buy("WELCOME10"), 409)
	order(bob, "bob-newonly", buy("NEWONLY"), 409)
	// 固定金额封顶，至少支付 1。取消后释放次数。
	fixed := order(bob, "bob-fixed", buy("FIXED"), 200)
	if fixed.Amount != 1 || fixed.Discount != 999 {
		t.Fatalf("fixed %+v", fixed)
	}
	c.call(t, "POST", "orders/"+fixed.ID.String()+"/cancel", bob, nil, 200)
	requireOK(t, c.pool.QueryRow(ctx, "SELECT state FROM coupon_uses WHERE order_id=$1", fixed.ID).Scan(&use))
	if use != "released" {
		t.Fatalf("cancelled coupon use %s", use)
	}
	order(bob, "bob-fixed-2", buy("FIXED"), 200)
	order(bob, "bob-fixed-3", buy("FIXED"), 200)
	order(bob, "bob-fixed-4", buy("FIXED"), 409)
	newcomer := order(carol, "carol-new", buy("NEWONLY"), 200)
	if newcomer.Amount != 500 {
		t.Fatalf("new only %+v", newcomer)
	}

	// 总量限制下并发抢券不超发。
	coupon(body{"code": "RACE", "total_limit": 3}, 200)
	racers := make([]string, 6)
	for i := range racers {
		id, token := c.member(t, "racer"+string(rune('a'+i))+"@example.test")
		fund(id, 10000)
		racers[i] = token
	}
	reset()
	var won atomic.Int32
	var wg sync.WaitGroup
	for i, token := range racers {
		wg.Go(func() {
			w := c.requestWith(idem("race-key-"+string(rune('a'+i))), "POST", "orders", token, buy("RACE"))
			if w.Code == 200 {
				won.Add(1)
			} else if w.Code != 409 {
				t.Errorf("race got %d", w.Code)
			}
		})
	}
	wg.Wait()
	var taken int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM coupon_uses u JOIN coupons c ON c.id=u.coupon_id WHERE c.code='RACE' AND u.state='reserved'").Scan(&taken))
	if won.Load() != 3 || taken != 3 {
		t.Fatalf("race winners %d, reserved %d", won.Load(), taken)
	}
	coupons := decode[[]promotion.CouponView](t, c.call(t, "GET", "admin/coupons", admin, nil, 200))
	if len(coupons) != 9 || coupons[0].Code != "RACE" || coupons[0].Taken != 3 {
		t.Fatalf("coupons %+v", coupons[0])
	}

	// 佣金：首单 20%，续费 5%，冻结后结算进佣金余额。
	summary := func() promotion.Summary {
		t.Helper()
		return decode[promotion.Summary](t, c.call(t, "GET", "affiliate", alice, nil, 200))
	}
	balance := func() (commission, frozen int64) {
		t.Helper()
		s := summary()
		if len(s.Balances) == 0 {
			return 0, 0
		}
		return s.Balances[0].Commission, s.Balances[0].Frozen
	}
	if cm, fr := balance(); cm != 0 || fr != 180 {
		t.Fatalf("after first order commission %d frozen %d", cm, fr)
	}
	renew := func(key string) subscription.Intent {
		o := order(bob, key, body{"kind": "renew", "version_id": pro.VersionID, "subscription_id": sub}, 200)
		pay(bob, o)
		return o
	}
	renew("bob-renew-1")
	if cm, fr := balance(); cm != 0 || fr != 230 {
		t.Fatalf("after renew commission %d frozen %d", cm, fr)
	}
	requireOK(t, c.promo.Sweep(ctx))
	if cm, fr := balance(); cm != 230 || fr != 0 {
		t.Fatalf("after sweep commission %d frozen %d", cm, fr)
	}
	list := decode[[]promotion.Commission](t, c.call(t, "GET", "affiliate/commissions", alice, nil, 200))
	if len(list) != 2 || list[0].State != "settled" || list[0].Amount != 50 || list[1].RateBps != 2000 {
		t.Fatalf("commissions %+v", list)
	}
	// 冻结中退款直接冲正，已结算退款从佣金余额扣回。
	pending := renew("bob-renew-2")
	refund := func(o subscription.Intent, status int) {
		t.Helper()
		c.call(t, "POST", "admin/orders/"+o.ID.String()+"/refund", admin, body{"revoke": false, "otp": next()}, status)
	}
	refund(pending, 200)
	if cm, fr := balance(); cm != 230 || fr != 0 {
		t.Fatalf("after frozen reversal commission %d frozen %d", cm, fr)
	}
	refund(first, 200)
	if cm, _ := balance(); cm != 50 {
		t.Fatalf("after settled reversal commission %d", cm)
	}
	c.call(t, "PATCH", "admin/invites/"+invite.ID.String(), admin, body{"first_bps": 3000, "renew_bps": 10001, "otp": next()}, 400)
	c.call(t, "PATCH", "admin/invites/"+invite.ID.String(), admin, body{"first_bps": 3000, "renew_bps": 1000, "otp": next()}, 200)
	renew("bob-renew-3")
	requireOK(t, c.promo.Sweep(ctx))
	if cm, _ := balance(); cm != 150 {
		t.Fatalf("after rate change commission %d", cm)
	}

	// 转入钱包：幂等与冲突。
	transfer := func(key, amount string, status int) {
		t.Helper()
		reset()
		c.callWith(t, idem(key), "POST", "affiliate/transfers", alice, body{"amount": amount, "currency": "USD"}, status)
	}
	transfer("alice-transfer-1", "20", 200)
	transfer("alice-transfer-1", "20", 200)
	transfer("alice-transfer-1", "21", 409)
	transfer("alice-transfer-2", "1000", 409)
	if cm, _ := balance(); cm != 130 {
		t.Fatalf("after transfer commission %d", cm)
	}

	// 提现默认关闭，由管理端开关控制。
	withdraw := func(key, amount string, status int) promotion.Withdrawal {
		t.Helper()
		reset()
		raw := c.callWith(t, idem(key), "POST", "affiliate/withdrawals", alice, body{"amount": amount, "currency": "USD", "destination": "bank 6222-0000-1111"}, status)
		if status != 200 {
			return promotion.Withdrawal{}
		}
		return decode[promotion.Withdrawal](t, raw)
	}
	if summary().Withdrawal || decode[promotion.Settings](t, c.call(t, "GET", "admin/affiliate/settings", admin, nil, 200)).Withdrawal {
		t.Fatal("withdrawal enabled by default")
	}
	withdraw("alice-w-0", "10", 403)
	c.call(t, "PUT", "admin/affiliate/settings", admin, body{"withdrawal": true, "otp": next()}, 200)
	if !summary().Withdrawal {
		t.Fatal("switch not visible to user")
	}
	withdraw("alice-w-big", "1000", 409)
	w := withdraw("alice-w-1", "100", 200)
	if again := withdraw("alice-w-1", "100", 200); again.ID != w.ID {
		t.Fatal("withdraw replay created a new request")
	}
	reset()
	c.callWith(t, idem("alice-w-1"), "POST", "affiliate/withdrawals", alice, body{"amount": "100", "currency": "USD", "destination": "other"}, 409)
	withdraw("alice-w-2", "10", 409)
	if cm, fr := balance(); cm != 30 || fr != 100 {
		t.Fatalf("pending withdrawal commission %d frozen %d", cm, fr)
	}
	mine := decode[[]promotion.Withdrawal](t, c.call(t, "GET", "affiliate/withdrawals", alice, nil, 200))
	detail := decode[promotion.Withdrawal](t, c.call(t, "GET", "admin/withdrawals/"+w.ID.String(), admin, nil, 200))
	queue := decode[[]promotion.Withdrawal](t, c.call(t, "GET", "admin/withdrawals?state=pending", admin, nil, 200))
	if len(mine) != 1 || mine[0].Destination != "" || detail.Destination != "bank 6222-0000-1111" || len(queue) != 1 || queue[0].Destination != "" {
		t.Fatalf("withdrawal views %+v %+v %+v", mine, detail, queue)
	}
	c.call(t, "GET", "admin/withdrawals?state=bogus", admin, nil, 400)
	review := func(id auth.ID, action string, status int) {
		c.call(t, "POST", "admin/withdrawals/"+id.String()+"/review", admin, body{"action": action, "note": "checked", "otp": next()}, status)
	}
	review(w.ID, "pay", 409)
	review(w.ID, "approve", 200)
	review(w.ID, "approve", 409)
	review(w.ID, "pay", 200)
	review(w.ID, "reject", 409)
	if cm, fr := balance(); cm != 30 || fr != 0 {
		t.Fatalf("paid withdrawal commission %d frozen %d", cm, fr)
	}
	// 关闭开关后已有申请仍可处理，新申请被拒。
	rejected := withdraw("alice-w-3", "30", 200)
	c.call(t, "PUT", "admin/affiliate/settings", admin, body{"withdrawal": false, "otp": next()}, 200)
	review(rejected.ID, "reject", 200)
	if cm, fr := balance(); cm != 30 || fr != 0 {
		t.Fatalf("rejected withdrawal commission %d frozen %d", cm, fr)
	}
	withdraw("alice-w-4", "10", 403)
	if again := withdraw("alice-w-3", "30", 200); again.State != "rejected" {
		t.Fatalf("replay after switch off %+v", again)
	}

	// 已结算佣金不足以扣回时退款整体失败。
	transfer("alice-transfer-3", "30", 200)
	renewed := renew("bob-renew-4")
	requireOK(t, c.promo.Sweep(ctx))
	transfer("alice-transfer-4", "100", 200)
	refund(renewed, 409)
	var state string
	requireOK(t, c.pool.QueryRow(ctx, "SELECT state FROM orders WHERE id=$1", renewed.ID).Scan(&state))
	if state != "completed" {
		t.Fatalf("failed refund left order %s", state)
	}

	// 账本全局平衡，审计齐全，收款信息不进日志。
	var total int64
	requireOK(t, c.pool.QueryRow(ctx, "SELECT coalesce(sum(amount),0) FROM ledger_entries").Scan(&total))
	var audits int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action LIKE 'coupon.%' OR action LIKE 'withdrawal.%' OR action LIKE 'settings.%' OR action='invite.rates'").Scan(&audits))
	if total != 0 || audits != 16 {
		t.Fatalf("ledger total %d, audits %d", total, audits)
	}
	if strings.Contains(c.logs.String(), "6222") {
		t.Fatal("withdrawal destination leaked into logs")
	}
	c.call(t, "GET", "admin/coupons", alice, nil, 401)
	c.call(t, "GET", "affiliate", admin, nil, 401)
	_ = aliceID
}
