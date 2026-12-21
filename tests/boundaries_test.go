//go:build integration

package tests

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/billing"
	"dtros.panel/backend/internal/ledger"
	"dtros.panel/backend/internal/nodes"
	"dtros.panel/backend/internal/notify"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/subscription"
	"dtros.panel/backend/internal/support"
)

func expect(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v want %v", err, want)
	}
}

func TestDomainBoundaries(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	user, _ := c.member(t, "owner@example.test")
	other, _ := c.member(t, "other@example.test")
	a := auth.Actor{ID: user}
	var empty auth.ID
	q := db.New(c.pool)
	c.call(t, "GET", "admin/node-groups", admin, nil, 200)
	c.call(t, "GET", "admin/withdrawals/"+user.String(), admin, nil, 404)
	_, err := c.promo.AdminWithdrawals(ctx, a, "", empty)
	expect(t, err, auth.Forbidden)
	_, err = c.promo.Withdrawal(ctx, a, user)
	expect(t, err, auth.Forbidden)
	expect(t, c.promo.Transfer(ctx, user, "bad", 1, "USD"), auth.Invalid)
	_, err = c.promo.Withdraw(ctx, user, "invalid-key", 0, "USD", "")
	expect(t, err, auth.Invalid)
	for _, scope := range []string{"unknown", "plan", "subscription", "group", "node", "global"} {
		_, err = c.nodes.AddPolicy(ctx, a, auth.Approval{}, nodes.NewPolicy{Name: "scope", Scope: scope})
		if scope == "global" {
			expect(t, err, auth.Forbidden)
		} else {
			expect(t, err, auth.Invalid)
		}
	}
	_, err = c.nodes.Nodes(ctx, a, empty)
	expect(t, err, auth.Forbidden)
	_, err = c.nodes.Policies(ctx, a, empty)
	expect(t, err, auth.Forbidden)
	_, err = c.nodes.Versions(ctx, a, user, empty)
	expect(t, err, auth.Forbidden)
	_, err = c.nodes.Receipts(ctx, a, user)
	expect(t, err, auth.Forbidden)
	_, err = c.notices.Templates(ctx, a)
	expect(t, err, auth.Forbidden)
	_, err = c.notices.Deliveries(ctx, a, "", empty)
	expect(t, err, auth.Forbidden)
	_, err = c.billing.Channels(ctx, a)
	expect(t, err, auth.Forbidden)
	_, err = c.billing.Reconciliations(ctx, a, false, empty)
	expect(t, err, auth.Forbidden)
	catalog := plan.New(c.pool, c.service)
	_, err = catalog.History(ctx, a, user, empty)
	expect(t, err, auth.Forbidden)
	_, err = catalog.Groups(ctx, a, empty)
	expect(t, err, auth.Forbidden)
	_, err = catalog.AddGroup(ctx, a, auth.Approval{}, " ")
	expect(t, err, auth.Invalid)
	expect(t, catalog.Configure(ctx, a, auth.Approval{}, user, plan.Settings{}), auth.Invalid)

	help := support.New(c.pool, c.service, nil)
	_, err = help.Upload(ctx, a, user, user, "a.txt", []byte("x"))
	expect(t, err, auth.Unavailable)
	_, err = help.AdminTicket(ctx, a, user)
	expect(t, err, auth.Forbidden)
	_, err = help.AdminTickets(ctx, a, "", empty, empty)
	expect(t, err, auth.Forbidden)

	// 支付前复核归属、渠道、到账时间和账户状态。
	deposit, err := c.billing.Deposit(ctx, user, "deposit-key", 10, "USD")
	requireOK(t, err)
	_, err = c.billing.Deposit(ctx, user, "x", 0, "usd")
	expect(t, err, auth.Invalid)
	_, err = c.billing.Order(ctx, other, deposit.ID)
	expect(t, err, auth.NotFound)
	_, err = c.billing.PayBalance(ctx, other, deposit.ID)
	expect(t, err, auth.NotFound)
	_, err = c.billing.PayBalance(ctx, user, deposit.ID)
	expect(t, err, auth.Conflict)
	expect(t, c.billing.Cancel(ctx, other, deposit.ID), auth.NotFound)
	balance, err := q.BalanceChannel(ctx)
	requireOK(t, err)
	for _, tc := range []struct {
		who, channel auth.ID
		want         error
	}{
		{user, empty, auth.Invalid}, {other, balance, auth.NotFound}, {user, user, auth.NotFound}, {user, balance, auth.Invalid},
	} {
		_, err = c.billing.Start(ctx, tc.who, deposit.ID, tc.channel)
		expect(t, err, tc.want)
	}
	expect(t, c.billing.Callback(ctx, user, "", "", nil), auth.NotFound)
	// 渠道密钥未装载时不得处理通知。有效签名也不能绕过报文结构校验。
	ch := decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/payment-channels", admin, body{"name": "bounds", "secret_ref": "mock", "fee_bps": 0, "otp": next()}, 200)).ID
	c.call(t, "PATCH", "admin/payment-channels/"+ch.String(), admin, body{"enabled": true, "otp": next()}, 200)
	unavailable := billing.New(c.pool, c.service, billing.Options{MaxDeposit: 100})
	expect(t, unavailable.Callback(ctx, ch, "", "", nil), auth.Unavailable)
	// 单笔充值上限可配置。
	_, err = unavailable.Deposit(ctx, user, "bounded-deposit", 101, "USD")
	expect(t, err, auth.Invalid)
	c.notify(t, ch, billing.Event{}, "", false, 400)
	actor, e := c.service.Authorize(ctx, admin, true)
	requireOK(t, e)
	expect(t, c.billing.Refund(ctx, actor, auth.Approval{OTP: next(), Request: "unknown-order"}, user, false), auth.NotFound)
	exec(t, c.pool, "UPDATE orders SET created_at=now()-interval '1 hour',expires_at=now()-interval '1 minute'")
	_, err = c.billing.Start(ctx, user, deposit.ID, balance)
	expect(t, err, auth.Conflict)
	expect(t, c.billing.Cancel(ctx, user, deposit.ID), nil)
	expect(t, c.billing.Cancel(ctx, user, deposit.ID), auth.Conflict)

	// 两个用户科目同一张凭证扣款，余额不足时两边都必须回滚。
	account := func(id auth.ID) int64 {
		b, e := ledger.Balance(ctx, q, id, "available", "USD")
		requireOK(t, e)
		return b
	}
	if account(user) != 0 {
		t.Fatal("opening balance")
	}
	post := func(key string, lines ...ledger.Line) error {
		return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
			_, e := ledger.Post(ctx, q.WithTx(tx), ledger.Posting{Key: key, Currency: "USD", Reason: "test", Lines: lines})
			return e
		})
	}
	seed := []ledger.Line{{User: user, Kind: "available", Amount: 10}, {User: other, Kind: "available", Amount: 10}, {Kind: "clearing", Amount: -20}}
	requireOK(t, post("seed", seed...))
	if post("seed", seed...) == nil {
		t.Fatal("duplicate")
	}
	expect(t, post("split", ledger.Line{User: other, Kind: "available", Amount: -11}, ledger.Line{User: user, Kind: "available", Amount: -9}, ledger.Line{Kind: "revenue", Amount: 20}), auth.Conflict)
	if account(user) != 10 || account(other) != 10 {
		t.Fatal("partial posting")
	}
	if _, err = ledger.Balance(ctx, q, user, "invalid", "USD"); err == nil {
		t.Fatal("invalid account")
	}
	if post("bad", ledger.Line{Kind: "bad", Amount: 1}) == nil {
		t.Fatal("invalid posting")
	}

	// 模板缺少变量时停止重试，服务剩余时间不足时不认领。
	exec(t, c.pool, "INSERT INTO notification_templates(event,locale,channel,subject,body) VALUES ('check.delivery','zh-CN','email','notice','{{.missing}}')")
	requireOK(t, notify.Emit(ctx, q, user, "check.delivery", "one", map[string]string{}))
	short, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	n, err := c.notices.Deliver(short, 1)
	requireOK(t, err)
	if n != 0 {
		t.Fatal("claimed late")
	}
	n, err = c.notices.Deliver(ctx, 1)
	requireOK(t, err)
	if n != 1 {
		t.Fatal("missing delivery")
	}
	var code string
	requireOK(t, c.pool.QueryRow(ctx, "SELECT d.error_code FROM delivery_attempts d JOIN notifications n ON n.id=d.notification_id WHERE n.state='failed'").Scan(&code))
	if code != "render_failed" {
		t.Fatal(code)
	}

	spec := body{"name": "Window", "period": "trial", "period_count": 7, "price": "0", "currency": "USD", "quota_bytes": "100", "device_limit": 1, "rate_bps": "0", "reset_rule": "anniversary", "otp": next()}
	v := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, spec, 200))
	c.call(t, "PATCH", "admin/plans/"+v.PlanID.String(), admin, body{"public": true, "sort_weight": 0, "stock": nil, "otp": next()}, 200)
	testPeriodCatchup(t, c, user, other, v.VersionID)
	exec(t, c.pool, "UPDATE users SET status='banned'")
	_, err = c.billing.PayBalance(ctx, user, deposit.ID)
	expect(t, err, auth.Forbidden)
	_, err = c.billing.Deposit(ctx, user, "user-ban", 10, "USD")
	expect(t, err, auth.Forbidden)
	_, err = c.billing.Deposit(ctx, balance, "bad-user", 10, "USD")
	expect(t, err, auth.NotFound)
	_, err = c.subs.Trial(ctx, user, v.VersionID)
	expect(t, err, auth.Forbidden)
	_, err = c.subs.Trial(ctx, balance, v.VersionID)
	expect(t, err, auth.NotFound)
	_, err = help.Open(ctx, user, support.NewTicket{Category: "tech", Subject: "test", Priority: "normal", Body: "hello"})
	expect(t, err, auth.Forbidden)
}

func testPeriodCatchup(t *testing.T, c *client, user, other, version auth.ID) {
	ctx := t.Context()
	var empty auth.ID
	_, err := c.subs.Trial(ctx, user, empty)
	expect(t, err, auth.Invalid)
	_, err = c.subs.Trial(ctx, user, user)
	expect(t, err, auth.NotFound)
	id, err := c.subs.Trial(ctx, user, version)
	requireOK(t, err)
	_, err = c.subs.Key(ctx, other, id, true)
	expect(t, err, auth.NotFound)
	expect(t, c.subs.Drop(ctx, user, id, empty), auth.Invalid)
	expect(t, c.subs.Drop(ctx, other, id, user), auth.NotFound)
	expect(t, c.subs.Change(ctx, other, id, "pause"), auth.NotFound)
	_, err = c.subs.History(ctx, user, id, empty, "unknown")
	expect(t, err, auth.Invalid)
	_, err = c.subs.Checkout(ctx, user, "bad-kind", subscription.Checkout{Request: subscription.Request{VersionID: version, Kind: "unknown"}})
	expect(t, err, auth.Invalid)
	_, err = c.subs.Checkout(ctx, user, "bad-trial", subscription.Checkout{Request: subscription.Request{VersionID: version, Kind: "purchase"}})
	expect(t, err, auth.Conflict)
	key, err := c.subs.Key(ctx, user, id, true)
	requireOK(t, err)
	device := "device-0123456789"
	_, err = c.subs.Download(ctx, key, device, "unknown")
	expect(t, err, auth.Invalid)
	_, err = c.subs.Download(ctx, "short", device, "json")
	expect(t, err, auth.Denied)
	data, err := c.subs.Download(ctx, key, device, "text")
	requireOK(t, err)
	if data != "" {
		t.Fatal("unexpected node")
	}
	exec(t, c.pool, "UPDATE traffic_periods SET used_bytes=quota_bytes")
	_, err = c.subs.Download(ctx, key, device, "json")
	expect(t, err, auth.Denied)
	expect(t, c.subs.Change(ctx, user, id, "pause"), nil)
	_, err = c.subs.Key(ctx, user, id, true)
	expect(t, err, auth.Conflict)
	// 模拟 Worker 中断多个周期，恢复时只补当期，已归档窗口仍可回查。
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month()-4, 1, 0, 0, 0, 0, time.UTC)
	_, err = c.pool.Exec(ctx, "UPDATE subscriptions SET starts_at=$1", start)
	requireOK(t, err)
	_, err = c.pool.Exec(ctx, "UPDATE traffic_periods SET starts_at=$1,ends_at=$2", start, start.AddDate(0, 1, 0))
	requireOK(t, err)
	requireOK(t, c.subs.Sweep(ctx))
	requireOK(t, c.subs.Sweep(ctx))
	var count int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM traffic_periods").Scan(&count))
	if count != 2 {
		t.Fatal(count)
	}
	requireOK(t, pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, e := q.LockOwned(ctx, db.LockOwnedParams{ID: id, UserID: user}); e != nil {
			return e
		}
		for _, at := range []time.Time{start.Add(-time.Second), start.AddDate(0, 2, 0)} {
			_, e := subscription.PeriodFor(ctx, q, id, at)
			if !errors.Is(e, auth.NotFound) {
				return errors.New("gap accepted")
			}
		}
		old, e := subscription.PeriodFor(ctx, q, id, start)
		if e != nil {
			return e
		}
		current, e := subscription.PeriodFor(ctx, q, id, time.Now())
		if e != nil {
			return e
		}
		future, e := subscription.PeriodFor(ctx, q, id, current.EndsAt.Time)
		if e != nil {
			return e
		}
		if old.UsedBytes != 100 || current.UsedBytes != 0 || !future.StartsAt.Time.Equal(current.EndsAt.Time) {
			return errors.New("period mismatch")
		}
		return nil
	}))
}
