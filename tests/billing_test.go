//go:build integration

package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/billing"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/subscription"
)

// notify 以渠道方身份发送签名回调。skewed 为真时使用超出允许范围的时间戳。
func (c *client) notify(t *testing.T, channel auth.ID, event billing.Event, signature string, skewed bool, status int) {
	t.Helper()
	raw, err := json.Marshal(event)
	requireOK(t, err)
	at := time.Now()
	if skewed {
		at = at.Add(-10 * time.Minute)
	}
	ts := strconv.FormatInt(at.Unix(), 10)
	if signature == "" {
		signature = billing.Sign(c.secret, ts, raw)
	}
	req := httptest.NewRequest("POST", "/api/v1/payments/callback/"+channel.String(), bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-DTROS-Timestamp", ts)
	req.Header.Set("X-DTROS-Signature", signature)
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("callback %s got %d %s, want %d", event.EventID, w.Code, w.Body.String(), status)
	}
}

func TestBilling(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	reset := func() { exec(t, c.pool, "DELETE FROM auth_limits") }

	publish := func(b body) plan.Published {
		b["otp"] = next()
		p := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, b, 200))
		c.call(t, "PATCH", "admin/plans/"+p.PlanID.String(), admin, body{"public": true, "sort_weight": 1, "stock": 2, "otp": next()}, 200)
		return p
	}
	pro := publish(body{"name": "Pro", "description": "", "period": "month", "period_count": 1, "price": "1200", "currency": "USD",
		"quota_bytes": "1000", "device_limit": 2, "rate_bps": "0", "renewable": true, "upgradable": false, "reset_rule": "anniversary", "tier": 1, "group_ids": []auth.ID{}})
	pack := publish(body{"name": "Pack", "description": "", "period": "pack", "period_count": 0, "price": "300", "currency": "USD",
		"quota_bytes": "500", "device_limit": 1, "rate_bps": "0", "renewable": false, "upgradable": false, "reset_rule": "none", "tier": 0, "group_ids": []auth.ID{}})
	stock := func() (n *int64) {
		requireOK(t, c.pool.QueryRow(ctx, "SELECT stock FROM plans WHERE id=$1", pro.PlanID).Scan(&n))
		return n
	}

	// 渠道配置：密钥引用必须已注入，新建渠道默认停用。
	c.call(t, "POST", "admin/payment-channels", admin, body{"name": "mock", "secret_ref": "absent", "fee_bps": 250, "otp": next()}, 400)
	channel := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/payment-channels", admin, body{"name": "mock", "secret_ref": "mock", "fee_bps": 250, "otp": next()}, 200)).ID
	c.call(t, "POST", "admin/payment-channels", admin, body{"name": "mock", "secret_ref": "mock", "fee_bps": 250, "otp": next()}, 409)
	var balanceChannel auth.ID
	requireOK(t, c.pool.QueryRow(ctx, "SELECT id FROM payment_channels WHERE provider='balance'").Scan(&balanceChannel))
	c.call(t, "PATCH", "admin/payment-channels/"+balanceChannel.String(), admin, body{"enabled": false, "otp": next()}, 404)
	// 余额、人工补单（决策 0016，停用且不可启用）两个内置渠道加新建的 mock 渠道。
	if n := len(decode[[]any](t, c.call(t, "GET", "admin/payment-channels", admin, nil, 200))); n != 3 {
		t.Fatalf("%d channels", n)
	}

	aliceID, alice := c.member(t, "alice@example.test")
	_, bob := c.member(t, "bob@example.test")
	if n := len(decode[[]any](t, c.call(t, "GET", "payment-channels", alice, nil, 200))); n != 0 {
		t.Fatal("disabled channel is listed")
	}
	idem := func(key string) http.Header { return http.Header{"Idempotency-Key": {key}} }
	deposit := decode[subscription.Intent](t, c.callWith(t, idem("alice-deposit-1"), "POST", "wallet/deposits", alice, body{"amount": "5000", "currency": "USD"}, 200))
	if replay := decode[subscription.Intent](t, c.callWith(t, idem("alice-deposit-1"), "POST", "wallet/deposits", alice, body{"amount": "5000", "currency": "USD"}, 200)); replay.ID != deposit.ID {
		t.Fatal("deposit replay created new order")
	}
	c.callWith(t, idem("alice-deposit-1"), "POST", "wallet/deposits", alice, body{"amount": "6000", "currency": "USD"}, 409)
	c.callWith(t, idem("alice-deposit-2"), "POST", "wallet/deposits", alice, body{"amount": "0", "currency": "USD"}, 400)
	c.callWith(t, idem("alice-deposit-3"), "POST", "wallet/deposits", alice, body{"amount": "10", "currency": "usd"}, 400)
	c.callWith(t, idem("alice-deposit-4"), "POST", "wallet/deposits", alice, body{"amount": "1000000001", "currency": "USD"}, 400)
	c.call(t, "POST", "orders/"+deposit.ID.String()+"/payments", alice, body{"channel_id": channel}, 409)
	c.call(t, "POST", "orders/"+deposit.ID.String()+"/pay-balance", alice, nil, 409)
	c.call(t, "PATCH", "admin/payment-channels/"+channel.String(), admin, body{"enabled": true, "otp": next()}, 200)
	reset()

	start := func(access string, order auth.ID) billing.Payment {
		t.Helper()
		return decode[billing.Payment](t, c.call(t, "POST", "orders/"+order.String()+"/payments", access, body{"channel_id": channel}, 200))
	}
	payment := start(alice, deposit.ID)
	// 外部支付截止时间按配置延长（默认 30 分钟）。
	var window float64
	requireOK(t, c.pool.QueryRow(t.Context(), "SELECT extract(epoch FROM expires_at-clock_timestamp())/60 FROM orders WHERE id=$1", deposit.ID).Scan(&window))
	if window < 29 || window > 30.01 {
		t.Fatalf("payment window %.2f minutes", window)
	}
	if again := start(alice, deposit.ID); again.ID != payment.ID || payment.State != "pending" || payment.Fee != 125 {
		t.Fatalf("payment %+v / %+v", payment, again)
	}
	c.call(t, "POST", "orders/"+deposit.ID.String()+"/payments", alice, body{"channel_id": balanceChannel}, 400)
	c.call(t, "POST", "orders/"+deposit.ID.String()+"/payments", bob, body{"channel_id": channel}, 404)
	// 支付中途换用另一个已启用渠道：409，原支付保持不变。
	other := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/payment-channels", admin, body{"name": "mock-b", "secret_ref": "mock", "fee_bps": 0, "otp": next()}, 200)).ID
	c.call(t, "PATCH", "admin/payment-channels/"+other.String(), admin, body{"enabled": true, "otp": next()}, 200)
	c.call(t, "POST", "orders/"+deposit.ID.String()+"/payments", alice, body{"channel_id": other}, 409)
	if again := start(alice, deposit.ID); again.ID != payment.ID {
		t.Fatalf("channel switch replaced payment %+v", again)
	}
	reset()
	success := func(id string, p billing.Payment) billing.Event {
		return billing.Event{EventID: id, ExternalID: p.ExternalID, State: "succeeded", Amount: p.Amount, Currency: p.Currency}
	}
	ev := success("evt-deposit", payment)
	c.notify(t, channel, ev, "00", false, 401)
	c.notify(t, channel, ev, "", true, 401)
	c.notify(t, balanceChannel, ev, "", false, 404)
	c.notify(t, channel, billing.Event{EventID: "evt-unknown", ExternalID: "mock_missing", State: "succeeded", Amount: 1, Currency: "USD"}, "", false, 404)
	// 同一事件并发重放只入账一次。
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { c.notify(t, channel, ev, "", false, 200) })
	}
	wg.Wait()
	ev.Amount = 4999
	c.notify(t, channel, ev, "", false, 409)
	reset()
	wallet := func(access string) string {
		t.Helper()
		w := decode[[]billing.Balance](t, c.call(t, "GET", "wallet", access, nil, 200))
		if len(w) == 0 {
			return "0"
		}
		return strconv.FormatInt(w[0].Available, 10)
	}
	if got := wallet(alice); got != "5000" {
		t.Fatalf("wallet %s", got)
	}
	if o := decode[struct{ State string }](t, c.call(t, "GET", "orders/"+deposit.ID.String(), alice, nil, 200)); o.State != "completed" {
		t.Fatal(o.State)
	}
	c.call(t, "GET", "orders/"+deposit.ID.String(), bob, nil, 404)

	// 余额支付：并发提交只成功一次，库存在同一事务扣减。
	buy := func(access, key string, b body) subscription.Intent {
		t.Helper()
		return decode[subscription.Intent](t, c.callWith(t, idem(key), "POST", "orders", access, b, 200))
	}
	first := buy(alice, "alice-pro-1", body{"kind": "purchase", "version_id": pro.VersionID})
	results := make(chan error, 8)
	for range cap(results) {
		wg.Go(func() {
			_, err := c.billing.PayBalance(ctx, aliceID, first.ID)
			results <- err
		})
	}
	wg.Wait()
	close(results)
	ok := 0
	for err := range results {
		if err == nil {
			ok++
		} else if !errors.Is(err, auth.Conflict) {
			t.Fatal(err)
		}
	}
	if ok != 1 || wallet(alice) != "3800" || *stock() != 1 {
		t.Fatalf("balance payment succeeded %d times, wallet %s, stock %d", ok, wallet(alice), *stock())
	}
	var aliceSub auth.ID
	requireOK(t, c.pool.QueryRow(ctx, "SELECT subscription_id FROM fulfillments WHERE order_id=$1", first.ID).Scan(&aliceSub))

	// 余额不足整体回滚，不扣库存。
	bobOrder := buy(bob, "bob-pro-1", body{"kind": "purchase", "version_id": pro.VersionID})
	c.call(t, "POST", "orders/"+bobOrder.ID.String()+"/pay-balance", bob, nil, 409)
	if *stock() != 1 {
		t.Fatal("failed balance payment kept reservation")
	}
	// 外部支付预留最后一件库存，之后无法下单。到账后先入钱包再扣款履约。
	bobPay := start(bob, bobOrder.ID)
	if *stock() != 0 {
		t.Fatal("payment did not reserve stock")
	}
	c.callWith(t, idem("alice-pro-2"), "POST", "orders", alice, body{"kind": "purchase", "version_id": pro.VersionID}, 409)
	c.call(t, "POST", "orders/"+bobOrder.ID.String()+"/pay-balance", bob, nil, 409)
	c.notify(t, channel, success("evt-bob", bobPay), "", false, 200)
	if o := decode[struct{ State string }](t, c.call(t, "GET", "orders/"+bobOrder.ID.String(), bob, nil, 200)); o.State != "completed" || wallet(bob) != "0" || *stock() != 0 {
		t.Fatalf("bob order %s wallet %s", o.State, wallet(bob))
	}
	if n := len(decode[[]any](t, c.call(t, "GET", "subscriptions", bob, nil, 200))); n != 1 {
		t.Fatalf("bob has %d subscriptions", n)
	}
	entries := decode[[]billing.Entry](t, c.call(t, "GET", "wallet/entries", bob, nil, 200))
	if len(entries) != 2 || entries[0].Amount != -1200 || entries[1].Amount != 1200 {
		t.Fatalf("bob entries %+v", entries)
	}
	reset()

	// 退款核对只能依赖显式关联，关单不会触发账本退款。
	claim := body{"category": "refund", "refund_order_id": bobOrder.ID, "priority": "normal", "subject": "Review", "body": "Please review"}
	c.call(t, "POST", "tickets", alice, claim, 404)
	opened := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "tickets", bob, claim, 200))
	c.call(t, "POST", "tickets", bob, claim, 409)
	c.call(t, "POST", "tickets/"+opened.ID.String()+"/close", bob, nil, 200)
	summary := decode[struct {
		External string `json:"external_id"`
		Claims   []struct {
			ID    auth.ID
			State string
		} `json:"refund_tickets"`
	}](t, c.call(t, "GET", "orders/"+bobOrder.ID.String()+"/summary", bob, nil, 200))
	if summary.External != bobPay.ExternalID || len(summary.Claims) != 1 || summary.Claims[0].ID != opened.ID || summary.Claims[0].State != "closed" || wallet(bob) != "0" {
		t.Fatal("refund summary or wallet mismatch")
	}
	claim["refund_order_id"] = deposit.ID
	c.call(t, "POST", "tickets", alice, claim, 409)
	claim["category"] = "support"
	c.call(t, "POST", "tickets", alice, claim, 400)
	reset()

	// 超时未付的支付中订单过期并释放库存。迟到的成功回调只入钱包。
	c.call(t, "PATCH", "admin/plans/"+pro.PlanID.String(), admin, body{"public": true, "sort_weight": 1, "stock": 1, "otp": next()}, 200)
	late := buy(bob, "bob-pro-2", body{"kind": "purchase", "version_id": pro.VersionID})
	latePay := start(bob, late.ID)
	exec(t, c.pool, "UPDATE orders SET created_at=clock_timestamp()-interval '1 hour',expires_at=clock_timestamp()-interval '1 second' WHERE id='"+late.ID.String()+"'")
	requireOK(t, c.billing.Sweep(ctx))
	if *stock() != 1 {
		t.Fatal("expired payment kept reservation")
	}
	c.notify(t, channel, success("evt-late", latePay), "", false, 200)
	if o := decode[struct{ State string }](t, c.call(t, "GET", "orders/"+late.ID.String(), bob, nil, 200)); o.State != "expired" || wallet(bob) != "1200" {
		t.Fatalf("late order %s wallet %s", o.State, wallet(bob))
	}
	// 用户取消后到账同样进入钱包。
	cancelled := buy(bob, "bob-pro-3", body{"kind": "purchase", "version_id": pro.VersionID})
	cancelPay := start(bob, cancelled.ID)
	c.call(t, "POST", "orders/"+cancelled.ID.String()+"/cancel", bob, nil, 200)
	c.call(t, "POST", "orders/"+cancelled.ID.String()+"/cancel", bob, nil, 409)
	if *stock() != 1 {
		t.Fatal("cancel kept reservation")
	}
	c.notify(t, channel, success("evt-cancelled", cancelPay), "", false, 200)
	if wallet(bob) != "2400" {
		t.Fatal(wallet(bob))
	}
	reset()

	// 失败回调释放库存，之后同一笔再报成功则入钱包。
	failing := buy(bob, "bob-pro-4", body{"kind": "purchase", "version_id": pro.VersionID})
	failPay := start(bob, failing.ID)
	failed := success("evt-fail", failPay)
	failed.State = "failed"
	c.notify(t, channel, failed, "", false, 200)
	if o := decode[struct{ State string }](t, c.call(t, "GET", "orders/"+failing.ID.String(), bob, nil, 200)); o.State != "failed" || *stock() != 1 {
		t.Fatalf("failed order %s", o.State)
	}
	c.notify(t, channel, success("evt-fail-then-paid", failPay), "", false, 200)
	if wallet(bob) != "3600" {
		t.Fatal(wallet(bob))
	}

	// 履约冲突回滚到保存点：订阅在支付期间被撤销，流量包无法加入，资金留在钱包。
	bobSub := decode[[]struct{ ID auth.ID }](t, c.call(t, "GET", "subscriptions", bob, nil, 200))[0].ID
	packOrder := buy(bob, "bob-pack-1", body{"kind": "pack", "version_id": pack.VersionID, "subscription_id": bobSub})
	packPay := start(bob, packOrder.ID)
	c.call(t, "POST", "subscriptions/"+bobSub.String()+"/state", bob, body{"action": "revoke"}, 200)
	c.notify(t, channel, success("evt-pack", packPay), "", false, 200)
	if o := decode[struct{ State string }](t, c.call(t, "GET", "orders/"+packOrder.ID.String(), bob, nil, 200)); o.State != "failed" || wallet(bob) != "3900" {
		t.Fatalf("pack order %s wallet %s", o.State, wallet(bob))
	}
	reset()

	// 金额不符记录对账差异且不入账。
	odd := buy(alice, "alice-pack-1", body{"kind": "pack", "version_id": pack.VersionID, "subscription_id": aliceSub})
	oddPay := start(alice, odd.ID)
	mismatch := success("evt-mismatch", oddPay)
	mismatch.Amount = 1
	c.notify(t, channel, mismatch, "", false, 200)
	if wallet(alice) != "3800" {
		t.Fatal(wallet(alice))
	}
	recs := decode[[]struct {
		ID             auth.ID `json:"id"`
		ObservedAmount string  `json:"observed_amount"`
	}](t, c.call(t, "GET", "admin/reconciliations?status=open", admin, nil, 200))
	if len(recs) != 1 || recs[0].ObservedAmount != "1" {
		t.Fatalf("reconciliations %+v", recs)
	}
	c.call(t, "GET", "admin/reconciliations?status=closed", admin, nil, 400)
	c.call(t, "POST", "admin/reconciliations/"+recs[0].ID.String()+"/resolve", admin, body{"otp": next()}, 200)
	c.call(t, "POST", "admin/reconciliations/"+recs[0].ID.String()+"/resolve", admin, body{"otp": next()}, 409)
	if n := len(decode[[]any](t, c.call(t, "GET", "admin/reconciliations?status=open", admin, nil, 200))); n != 0 {
		t.Fatal("resolved reconciliation still open")
	}

	// 管理员退款回钱包并撤销订阅，重复退款冲突。权限不足的管理员被拒绝。
	c.call(t, "POST", "admin/orders/"+deposit.ID.String()+"/refund", admin, body{"revoke": false, "otp": next()}, 409)
	c.call(t, "POST", "admin/orders/"+first.ID.String()+"/refund", admin, body{"otp": next()}, 400)
	c.call(t, "POST", "admin/orders/"+first.ID.String()+"/refund", admin, body{"revoke": true, "otp": next()}, 200)
	c.call(t, "POST", "admin/orders/"+first.ID.String()+"/refund", admin, body{"revoke": true, "otp": next()}, 409)
	if v := decode[view](t, c.call(t, "GET", "subscriptions/"+aliceSub.String(), alice, nil, 200)); v.State != "revoked" || wallet(alice) != "5000" {
		t.Fatalf("refund state %s wallet %s", v.State, wallet(alice))
	}
	c.call(t, "POST", "admin/orders/"+first.ID.String()+"/refund", alice, body{"revoke": true, "otp": "000000"}, 401)

	// 账本不变量：每个币种所有分录合计为零，收入等于未退款的已完成套餐订单金额。
	var total, revenue, earned int64
	requireOK(t, c.pool.QueryRow(ctx, `SELECT coalesce(sum(e.amount),0)::bigint,
 coalesce(sum(e.amount) FILTER (WHERE a.kind='revenue'),0)::bigint,
 (SELECT coalesce(sum(amount),0)::bigint FROM orders WHERE state='completed' AND kind<>'deposit')
 FROM ledger_entries e JOIN ledger_accounts a ON a.id=e.account_id`).Scan(&total, &revenue, &earned))
	if total != 0 || revenue != earned || revenue != 1200 {
		t.Fatalf("ledger total %d revenue %d earned %d", total, revenue, earned)
	}
	var reversal bool
	requireOK(t, c.pool.QueryRow(ctx, "SELECT reversal_of IS NOT NULL FROM ledger_transactions WHERE business_key=$1", "refund:"+first.ID.String()).Scan(&reversal))
	if !reversal {
		t.Fatal("refund is not linked to original posting")
	}
}
