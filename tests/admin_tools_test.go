//go:build integration

package tests

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/billing"
	"dtros.panel/backend/internal/plan"
)

// staffAdmin 以指定角色创建管理员并登录，返回令牌与取下一动态码的函数。
func (c *client) staffAdmin(t *testing.T, email string, role auth.ID) (string, func() string) {
	t.Helper()
	raw := make([]byte, 20)
	rand.Read(raw)
	secret := base32.StdEncoding.EncodeToString(raw)
	password := rand.Text()
	_, err := c.service.ProvisionAdmin(t.Context(), auth.Provision{Email: email, Password: password, Secret: secret, OTP: otpCode(t, secret, -1), Role: role})
	requireOK(t, err)
	var tokens auth.Tokens
	requireOK(t, json.Unmarshal(c.call(t, "POST", "admin/auth/login", "", body{"email": email, "password": password, "otp": otpCode(t, secret, 0)}, 200), &tokens))
	return tokens.Access, func() string {
		exec(t, c.pool, "UPDATE admins SET last_totp_step=-1 WHERE email='"+email+"'")
		exec(t, c.pool, "DELETE FROM auth_limits")
		return otpCode(t, secret, 0)
	}
}

func TestAdminTools(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	audits := func(action string) (n int) {
		requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action=$1", action).Scan(&n))
		return n
	}

	// 受限管理员：只有 users.read，不能建用户、调余额或补单；权限检查先于动态码。
	var readRole, financeRole auth.ID
	requireOK(t, json.Unmarshal(c.call(t, "POST", "admin/roles", admin, body{"name": "reader", "permissions": []string{"users.read"}, "otp": next()}, 200), &readRole))
	requireOK(t, json.Unmarshal(c.call(t, "POST", "admin/roles", admin, body{"name": "finance", "permissions": []string{"finance.adjust"}, "otp": next()}, 200), &financeRole))
	reader, _ := c.staffAdmin(t, "reader@example.test", readRole)

	// 代建用户：无密码，邮箱规范化，重复 409，参数非法 400，动态码错误 401。
	c.call(t, "POST", "admin/users", reader, body{"email": "made@example.test", "status": "active", "display_name": "", "otp": "000000"}, 403)
	c.call(t, "POST", "admin/users", admin, body{"email": "made@example.test", "status": "active", "display_name": "", "otp": "000000"}, 401)
	exec(t, c.pool, "DELETE FROM auth_limits")
	c.call(t, "POST", "admin/users", admin, body{"email": "made@example.test", "status": "banned", "display_name": "", "otp": next()}, 400)
	made := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/users", admin, body{"email": " Made@Example.test ", "status": "active", "display_name": "Made", "otp": next()}, 200)).ID
	c.call(t, "POST", "admin/users", admin, body{"email": "made@example.test", "status": "pending", "display_name": "", "otp": next()}, 409)
	var hasPassword bool
	var stored string
	requireOK(t, c.pool.QueryRow(ctx, "SELECT password_hash IS NOT NULL, email FROM users WHERE id=$1", made).Scan(&hasPassword, &stored))
	if hasPassword || stored != "made@example.test" {
		t.Fatalf("created user password=%v email=%s", hasPassword, stored)
	}
	// 代建用户经找回密码设定口令：邮件验证码证明邮箱归属，之后可登录并下单（下单要求已验证）。
	madePassword := "made-password-0123"
	c.call(t, "POST", "auth/reset", "", body{"email": "made@example.test", "password": madePassword, "code": c.code(t, "made@example.test", "reset", "")}, 200)
	madeToken := c.login(t, "made@example.test", madePassword, "").Access
	c.callWith(t, idem("made-deposit"), "POST", "wallet/deposits", madeToken, body{"amount": "100", "currency": "USD"}, 200)

	// 改资料：改邮箱撤销会话并清除验证标记；与他人重复 409；不存在 404。
	alice, aliceToken := c.member(t, "alice@example.test")
	c.call(t, "PATCH", "admin/users/"+alice.String(), admin, body{"email": "made@example.test", "display_name": "", "otp": next()}, 409)
	c.call(t, "PATCH", "admin/users/"+made.String(), admin, body{"email": "made@example.test", "display_name": "Renamed", "otp": next()}, 200)
	c.call(t, "GET", "user/profile", aliceToken, nil, 200)
	c.call(t, "PATCH", "admin/users/"+alice.String(), admin, body{"email": "alice2@example.test", "display_name": "Alice", "otp": next()}, 200)
	c.call(t, "GET", "user/profile", aliceToken, nil, 401)
	var verified bool
	requireOK(t, c.pool.QueryRow(ctx, "SELECT verified_at IS NOT NULL FROM users WHERE id=$1", alice).Scan(&verified))
	if verified {
		t.Fatal("admin email change kept verification")
	}
	c.call(t, "PATCH", "admin/users/"+auth.ID{Bytes: [16]byte{1}, Valid: true}.String(), admin, body{"email": "x@example.test", "display_name": "", "otp": next()}, 404)
	if audits("user.create") != 1 || audits("user.update") != 2 {
		t.Fatalf("user audits create=%d update=%d", audits("user.create"), audits("user.update"))
	}

	// 余额调整：账本借贷平衡，幂等重放不重复记账，同键不同内容 409，扣回不能透支。
	adjust := func(token, key string, amount, otp string, status int) billing.Adjustment {
		t.Helper()
		raw := c.callWith(t, idem(key), "POST", "admin/users/"+made.String()+"/balance", token,
			body{"amount": amount, "currency": "USD", "reason": "compensation", "otp": otp}, status)
		var out billing.Adjustment
		if status == 200 {
			requireOK(t, json.Unmarshal(raw, &out))
		}
		return out
	}
	adjust(reader, "adjust-0001", "8000", "000000", 403)
	first := adjust(admin, "adjust-0001", "8000", next(), 200)
	replay := adjust(admin, "adjust-0001", "8000", next(), 200)
	if first.Available != 8000 || replay.ID != first.ID || replay.Available != 8000 {
		t.Fatalf("adjust %+v replay %+v", first, replay)
	}
	adjust(admin, "adjust-0001", "9000", next(), 409)
	adjust(admin, "adjust-0002", "-9000", next(), 409)
	adjust(admin, "adjust-0003", "0", next(), 400)
	c.callWith(t, nil, "POST", "admin/users/"+made.String()+"/balance", admin, body{"amount": "1", "currency": "USD", "reason": "x", "otp": next()}, 400)
	var postings, unbalanced int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM ledger_transactions WHERE reason='adjustment'").Scan(&postings))
	requireOK(t, c.pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT transaction_id FROM ledger_entries GROUP BY transaction_id HAVING sum(amount)<>0) x`).Scan(&unbalanced))
	if postings != 1 || unbalanced != 0 {
		t.Fatalf("adjustment postings=%d unbalanced=%d", postings, unbalanced)
	}

	// 两名财务管理员并发各扣 5000（余额 8000）：恰好一笔成功，余额不为负。
	f1, n1 := c.staffAdmin(t, "finance1@example.test", financeRole)
	f2, n2 := c.staffAdmin(t, "finance2@example.test", financeRole)
	o1, o2 := n1(), n2()
	codes := make(chan int, 2)
	var wg sync.WaitGroup
	for i, pair := range [][2]string{{f1, o1}, {f2, o2}} {
		wg.Go(func() {
			w := c.requestWith(http.Header{"Idempotency-Key": {"concurrent-" + string(rune('a'+i))}}, "POST", "admin/users/"+made.String()+"/balance", pair[0],
				body{"amount": "-5000", "currency": "USD", "reason": "chargeback", "otp": pair[1]})
			codes <- w.Code
		})
	}
	wg.Wait()
	close(codes)
	ok := 0
	for code := range codes {
		if code == 200 {
			ok++
		} else if code != 409 {
			t.Fatalf("concurrent deduction status %d", code)
		}
	}
	var balance int64
	requireOK(t, c.pool.QueryRow(ctx, `SELECT coalesce(sum(e.amount),0) FROM ledger_entries e JOIN ledger_accounts a ON a.id=e.account_id
 WHERE a.user_id=$1 AND a.kind='available' AND a.currency='USD'`, made).Scan(&balance))
	if ok != 1 || balance != 3000 {
		t.Fatalf("concurrent deductions ok=%d balance=%d", ok, balance)
	}
	if audits("balance.adjust") != 3 {
		t.Fatalf("balance audits %d", audits("balance.adjust"))
	}

	// 人工补单：充值单直接入账；套餐单走扣款与履约，只履约一次；已完成订单 409；受限管理员 403。
	bob, bobToken := c.member(t, "bob@example.test")
	deposit := decode[struct{ ID auth.ID }](t, c.callWith(t, idem("bob-deposit-1"), "POST", "wallet/deposits", bobToken, body{"amount": "2500", "currency": "USD"}, 200)).ID
	complete := func(token, key string, order auth.ID, otp string, status int) {
		t.Helper()
		c.callWith(t, idem(key), "POST", "admin/orders/"+order.String()+"/complete", token, body{"reason": "bank transfer 42", "otp": otp}, status)
	}
	complete(reader, "manual-0001", deposit, "000000", 403)
	complete(admin, "short", deposit, next(), 400)
	complete(admin, "manual-0001", deposit, next(), 200)
	complete(admin, "manual-0001", deposit, next(), 200)
	complete(admin, "manual-0002", deposit, next(), 409)
	var state string
	requireOK(t, c.pool.QueryRow(ctx, "SELECT state FROM orders WHERE id=$1", deposit).Scan(&state))
	wallet := decode[[]billing.Balance](t, c.call(t, "GET", "wallet", bobToken, nil, 200))
	if state != "completed" || len(wallet) != 1 || wallet[0].Available != 2500 {
		t.Fatalf("manual deposit state=%s wallet=%+v", state, wallet)
	}

	pro := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, body{"name": "Pro", "description": "", "period": "month", "period_count": 1, "price": "1200", "currency": "USD",
		"quota_bytes": "1000", "device_limit": 2, "rate_bps": "0", "renewable": true, "upgradable": false, "reset_rule": "anniversary", "tier": 1, "group_ids": []auth.ID{}, "otp": next()}, 200))
	c.call(t, "PATCH", "admin/plans/"+pro.PlanID.String(), admin, body{"public": true, "sort_weight": 1, "stock": 1, "otp": next()}, 200)
	order := decode[struct{ ID auth.ID }](t, c.callWith(t, idem("bob-order-1"), "POST", "orders", bobToken, body{"kind": "purchase", "version_id": pro.VersionID}, 200)).ID
	// 已过期的待支付订单也可人工补单。
	exec(t, c.pool, "UPDATE orders SET created_at=clock_timestamp()-interval '2 hours',expires_at=clock_timestamp()-interval '1 hour',state='expired' WHERE id='"+order.String()+"'")
	complete(admin, "manual-0003", order, next(), 200)
	complete(admin, "manual-0003", order, next(), 200)
	var fulfilments, subs, payments, stock int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM fulfillments WHERE order_id=$1", order).Scan(&fulfilments))
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM subscriptions WHERE user_id=$1", bob).Scan(&subs))
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM payments WHERE order_id=$1 AND state='succeeded'", order).Scan(&payments))
	requireOK(t, c.pool.QueryRow(ctx, "SELECT stock FROM plans WHERE id=$1", pro.PlanID).Scan(&stock))
	requireOK(t, c.pool.QueryRow(ctx, "SELECT state FROM orders WHERE id=$1", order).Scan(&state))
	if fulfilments != 1 || subs != 1 || payments != 1 || stock != 0 || state != "completed" {
		t.Fatalf("manual order fulfil=%d subs=%d payments=%d stock=%d state=%s", fulfilments, subs, payments, stock, state)
	}
	// 订单金额经人工渠道入钱包再扣回，钱包仍为充值所得的 2500。
	wallet = decode[[]billing.Balance](t, c.call(t, "GET", "wallet", bobToken, nil, 200))
	if wallet[0].Available != 2500 {
		t.Fatalf("wallet after manual order %+v", wallet)
	}
	// 库存已售完：另一张订单补单冲突并整体回滚，不留下收款记录。
	exec(t, c.pool, "UPDATE plans SET stock=1 WHERE id='"+pro.PlanID.String()+"'")
	second := decode[struct{ ID auth.ID }](t, c.callWith(t, idem("bob-order-2"), "POST", "orders", bobToken, body{"kind": "purchase", "version_id": pro.VersionID}, 200))
	exec(t, c.pool, "UPDATE plans SET stock=0 WHERE id='"+pro.PlanID.String()+"'")
	{
		complete(admin, "manual-0004", second.ID, next(), 409)
		requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM payments WHERE order_id=$1", second.ID).Scan(&payments))
		if payments != 0 {
			t.Fatal("conflicting manual completion left a payment")
		}
	}
	var events int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM order_events WHERE admin_id IS NOT NULL AND reason='manual'").Scan(&events))
	if audits("order.manual_complete") != 4 || events != 2 {
		t.Fatalf("manual audits=%d events=%d", audits("order.manual_complete"), events)
	}
	// 人工渠道不能被启用，也不出现在用户可选渠道中。
	var manual auth.ID
	requireOK(t, c.pool.QueryRow(ctx, "SELECT id FROM payment_channels WHERE provider='manual'").Scan(&manual))
	c.call(t, "PATCH", "admin/payment-channels/"+manual.String(), admin, body{"enabled": true, "otp": next()}, 404)

	// 不存在的用户与订单 404；用户已取消的订单不能人工补单（409），且不留下收款记录或审计。
	c.callWith(t, idem("adjust-missing"), "POST", "admin/users/"+deposit.String()+"/balance", admin, body{"amount": "100", "currency": "USD", "reason": "x", "otp": next()}, 404)
	complete(admin, "manual-0005", bob, next(), 404)
	cancelled := decode[struct{ ID auth.ID }](t, c.callWith(t, idem("bob-deposit-2"), "POST", "wallet/deposits", bobToken, body{"amount": "700", "currency": "USD"}, 200)).ID
	c.call(t, "POST", "orders/"+cancelled.String()+"/cancel", bobToken, nil, 200)
	complete(admin, "manual-0006", cancelled, next(), 409)
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM payments WHERE order_id=$1", cancelled).Scan(&payments))
	if payments != 0 || audits("order.manual_complete") != 4 || audits("balance.adjust") != 3 {
		t.Fatalf("rejected admin tools payments=%d manual=%d adjust=%d", payments, audits("order.manual_complete"), audits("balance.adjust"))
	}
}
