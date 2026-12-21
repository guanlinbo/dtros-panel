//go:build integration

package tests

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/billing"
	"dtros.panel/backend/internal/notify"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/subscription"
)

// TestAutoRenew 覆盖自动续费：余额充足时并发运行只续费一次，余额不足不扣款并通知，关闭开关不续费，
// 不可续费的版本记为 unavailable，同一周期按间隔重试且不超过次数。
func TestAutoRenew(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	publish := func(b body) plan.Published {
		b["otp"] = next()
		p := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, b, 200))
		c.call(t, "PATCH", "admin/plans/"+p.PlanID.String(), admin, body{"public": true, "sort_weight": 1, "stock": 20, "otp": next()}, 200)
		return p
	}
	pro := publish(body{"name": "Pro", "description": "", "period": "month", "period_count": 1, "price": "1200", "currency": "USD",
		"quota_bytes": "1000", "device_limit": 2, "rate_bps": "0", "renewable": true, "upgradable": false, "reset_rule": "anniversary", "tier": 1, "group_ids": []auth.ID{}})
	fixed := publish(body{"name": "Fixed", "description": "", "period": "month", "period_count": 1, "price": "100", "currency": "USD",
		"quota_bytes": "1000", "device_limit": 1, "rate_bps": "0", "renewable": false, "upgradable": false, "reset_rule": "anniversary", "tier": 0, "group_ids": []auth.ID{}})
	channel := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/payment-channels", admin, body{"name": "mock", "secret_ref": "mock", "fee_bps": 0, "otp": next()}, 200)).ID
	c.call(t, "PATCH", "admin/payment-channels/"+channel.String(), admin, body{"enabled": true, "otp": next()}, 200)
	exec(t, c.pool, "DELETE FROM auth_limits")

	idem := func(key string) http.Header { return http.Header{"Idempotency-Key": {key}} }
	// fund 经 Mock 渠道充值并确认到账。
	fund := func(access, key, amount string) {
		t.Helper()
		d := decode[subscription.Intent](t, c.callWith(t, idem(key), "POST", "wallet/deposits", access, body{"amount": amount, "currency": "USD"}, 200))
		p := decode[billing.Payment](t, c.call(t, "POST", "orders/"+d.ID.String()+"/payments", access, body{"channel_id": channel}, 200))
		c.notify(t, channel, billing.Event{EventID: "evt-" + key, ExternalID: p.ExternalID, State: "succeeded", Amount: p.Amount, Currency: p.Currency}, "", false, 200)
	}
	buy := func(user auth.ID, access, key string, version auth.ID) auth.ID {
		t.Helper()
		o := decode[subscription.Intent](t, c.callWith(t, idem(key), "POST", "orders", access, body{"kind": "purchase", "version_id": version}, 200))
		sub, err := c.billing.PayBalance(ctx, user, o.ID)
		requireOK(t, err)
		return sub
	}
	balance := func(user auth.ID) (n int64) {
		requireOK(t, c.pool.QueryRow(ctx, `SELECT coalesce(sum(e.amount),0) FROM ledger_accounts a LEFT JOIN ledger_entries e ON e.account_id=a.id
 WHERE a.user_id=$1 AND a.kind='available' AND a.currency='USD'`, user).Scan(&n))
		return n
	}
	due := func(sub auth.ID) {
		exec(t, c.pool, "UPDATE subscriptions SET expires_at=now()+interval '2 hours' WHERE id='"+sub.String()+"'")
	}
	inbox := func(access, event string) (n int) {
		for _, m := range decode[notify.Inbox](t, c.call(t, "GET", "notifications", access, nil, 200)).Messages {
			if m.Event == event {
				if m.Body == "" || strings.Contains(m.Body, "{{") {
					t.Fatalf("notice %s rendered %q", event, m.Body)
				}
				n++
			}
		}
		return n
	}
	renewal := func(access string, sub auth.ID) *billing.Renewal {
		return decode[struct{ Last *billing.Renewal }](t, c.call(t, "GET", "subscriptions/"+sub.String()+"/renewal", access, nil, 200)).Last
	}

	aliceID, alice := c.member(t, "alice@example.test")
	bobID, bob := c.member(t, "bob@example.test")
	exec(t, c.pool, "DELETE FROM auth_limits")
	fund(alice, "alice-fund-5000", "5000")
	fund(bob, "bob-fund-1400", "1400")
	aliceSub := buy(aliceID, alice, "alice-pro-order", pro.VersionID)
	bobSub := buy(bobID, bob, "bob-pro-order", pro.VersionID)
	bobFixed := buy(bobID, bob, "bob-fixed-order", fixed.VersionID)
	if balance(aliceID) != 3800 || balance(bobID) != 100 {
		t.Fatalf("balances %d %d", balance(aliceID), balance(bobID))
	}
	c.call(t, "GET", "subscriptions/"+aliceSub.String()+"/renewal", bob, nil, 404)
	if renewal(alice, aliceSub) != nil {
		t.Fatal("renewal reported before any attempt")
	}

	// 未进入到期窗口时不处理。
	c.call(t, "POST", "subscriptions/"+aliceSub.String()+"/state", alice, body{"action": "auto_on"}, 200)
	if n, err := c.billing.Renew(ctx); err != nil || n != 0 {
		t.Fatalf("renewed outside window: %d %v", n, err)
	}

	// 余额充足：并发运行只续费一次，到期时间顺延一个周期。
	due(aliceSub)
	type view struct {
		ExpiresAt time.Time `json:"expires_at"`
		AutoRenew bool      `json:"auto_renew"`
	}
	before := decode[view](t, c.call(t, "GET", "subscriptions/"+aliceSub.String(), alice, nil, 200))
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for range 6 {
		wg.Go(func() {
			n, err := c.billing.Renew(ctx)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += n
			mu.Unlock()
		})
	}
	wg.Wait()
	after := decode[view](t, c.call(t, "GET", "subscriptions/"+aliceSub.String(), alice, nil, 200))
	var orders, attempts int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM orders WHERE subscription_id=$1 AND kind='renew' AND state='completed'", aliceSub).Scan(&orders))
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM renewal_attempts WHERE subscription_id=$1", aliceSub).Scan(&attempts))
	if total != 1 || orders != 1 || attempts != 1 || balance(aliceID) != 2600 || !after.ExpiresAt.After(before.ExpiresAt.AddDate(0, 0, 27)) || !after.AutoRenew {
		t.Fatalf("auto renew total=%d orders=%d attempts=%d balance=%d expires %v -> %v auto=%v",
			total, orders, attempts, balance(aliceID), before.ExpiresAt, after.ExpiresAt, after.AutoRenew)
	}
	if r := renewal(alice, aliceSub); r == nil || r.Outcome != "renewed" || r.Attempt != 1 {
		t.Fatalf("last renewal %+v", r)
	}
	if inbox(alice, "subscription.renewed") != 1 {
		t.Fatal("renewal notice missing")
	}
	if n, err := c.billing.Renew(ctx); err != nil || n != 0 || balance(aliceID) != 2600 {
		t.Fatalf("second sweep renewed again: %d %v", n, err)
	}

	// 余额不足：不扣款、不建成功订单，记录原因并通知一次；8 小时内不重试，之后重试仍只通知一次，最多 3 次。
	c.call(t, "POST", "subscriptions/"+bobSub.String()+"/state", bob, body{"action": "auto_on"}, 200)
	due(bobSub)
	if n, err := c.billing.Renew(ctx); err != nil || n != 0 {
		t.Fatalf("insufficient renewal: %d %v", n, err)
	}
	if r := renewal(bob, bobSub); r == nil || r.Outcome != "insufficient" || balance(bobID) != 100 {
		t.Fatalf("insufficient renewal %+v balance %d", r, balance(bobID))
	}
	if inbox(bob, "subscription.renew_failed") != 1 {
		t.Fatal("failure notice missing")
	}
	count := func(sub auth.ID) (n int) {
		requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM renewal_attempts WHERE subscription_id=$1", sub).Scan(&n))
		return n
	}
	if _, err := c.billing.Renew(ctx); err != nil || count(bobSub) != 1 {
		t.Fatalf("retried within interval: %d %v", count(bobSub), err)
	}
	for i := 2; i <= 4; i++ {
		exec(t, c.pool, "UPDATE renewal_attempts SET created_at=created_at-interval '9 hours' WHERE subscription_id='"+bobSub.String()+"'")
		_, err := c.billing.Renew(ctx)
		requireOK(t, err)
		if want := min(i, 3); count(bobSub) != want {
			t.Fatalf("attempt %d recorded %d", i, count(bobSub))
		}
	}
	if inbox(bob, "subscription.renew_failed") != 1 || balance(bobID) != 100 {
		t.Fatal("repeated failure notices or charge")
	}

	// 充值后的下一个到期周期可以续费：到期时间变化即为新周期，次数重新计算。
	fund(bob, "bob-topup", "2000")
	exec(t, c.pool, "UPDATE subscriptions SET expires_at=now()+interval '3 hours' WHERE id='"+bobSub.String()+"'")
	if n, err := c.billing.Renew(ctx); err != nil || n != 1 || balance(bobID) != 900 {
		t.Fatalf("renew after top up: %d %v balance %d", n, err, balance(bobID))
	}

	// 关闭开关后不续费。
	c.call(t, "POST", "subscriptions/"+aliceSub.String()+"/state", alice, body{"action": "auto_off"}, 200)
	due(aliceSub)
	if n, err := c.billing.Renew(ctx); err != nil || n != 0 || balance(aliceID) != 2600 {
		t.Fatalf("renewed with auto renew off: %d %v", n, err)
	}

	// 不可续费的版本（开关只能经异常数据打开）记为 unavailable，不扣款。
	exec(t, c.pool, "UPDATE subscriptions SET auto_renew=true,expires_at=now()+interval '2 hours' WHERE id='"+bobFixed.String()+"'")
	before900 := balance(bobID)
	if _, err := c.billing.Renew(ctx); err != nil {
		t.Fatal(err)
	}
	if r := renewal(bob, bobFixed); r == nil || r.Outcome != "unavailable" || balance(bobID) != before900 {
		t.Fatalf("non-renewable version %+v", r)
	}

	// 已过期的订阅不自动续费。
	exec(t, c.pool, "UPDATE subscriptions SET auto_renew=true,starts_at=now()-interval '1 day',expires_at=now()-interval '1 minute' WHERE id='"+aliceSub.String()+"'")
	if n, err := c.billing.Renew(ctx); err != nil || n != 0 || balance(aliceID) != 2600 {
		t.Fatalf("expired subscription renewed: %d %v", n, err)
	}
}
