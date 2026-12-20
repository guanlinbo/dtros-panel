//go:build integration

package tests

import (
	"bytes"
	"encoding/csv"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/ledger"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/promotion"
	"dtros.panel/backend/internal/report"
	"dtros.panel/backend/internal/subscription"
)

func TestReports(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	reset := func() { exec(t, c.pool, "DELETE FROM auth_limits") }
	today := time.Now().UTC().Format(time.DateOnly)

	publish := func(name, price, cur string) plan.Published {
		p := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, body{"name": name, "description": "", "period": "month", "period_count": 1, "price": price, "currency": cur,
			"quota_bytes": "1000", "device_limit": 2, "rate_bps": "0", "renewable": true, "upgradable": false, "reset_rule": "anniversary", "tier": 1, "group_ids": []auth.ID{}, "otp": next()}, 200))
		c.call(t, "PATCH", "admin/plans/"+p.PlanID.String(), admin, body{"public": true, "sort_weight": 1, "stock": nil, "otp": next()}, 200)
		return p
	}
	pro, euro := publish("Pro", "1000", "USD"), publish("=CMD()", "500", "EUR")
	now := time.Now().UTC()
	c.call(t, "POST", "admin/coupons", admin, body{"code": "WELCOME10", "kind": "percent", "value": "1000", "currency": "USD", "minimum": "0", "new_only": false, "user_limit": 1,
		"starts_at": now.Add(-time.Hour), "ends_at": now.Add(24 * time.Hour), "otp": next()}, 200)

	aliceID, alice := c.member(t, "alice@example.test")
	invite := decode[promotion.Invite](t, c.call(t, "POST", "invites", alice, nil, 200))
	pw := "correct horse battery staple"
	c.call(t, "POST", "auth/register", "", body{"email": "bob@example.test", "password": pw, "code": c.code(t, "bob@example.test", "register", ""), "invite": invite.Code}, 200)
	bob := c.login(t, "bob@example.test", pw, "").Access
	var bobID auth.ID
	requireOK(t, c.pool.QueryRow(ctx, "SELECT id FROM users WHERE email='bob@example.test'").Scan(&bobID))
	carolID, carol := c.member(t, "carol@example.test")

	// 以 payment 凭证模拟外部到账，口径与回调入账相同。
	deposit := func(user auth.ID, amount int64, cur string) {
		requireOK(t, pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
			_, err := ledger.Post(ctx, db.New(tx), ledger.Posting{Key: "test-payment:" + user.String() + cur, Currency: cur, Reason: "payment",
				Lines: []ledger.Line{{User: user, Kind: "available", Amount: amount}, {Kind: "clearing", Amount: -amount}}})
			return err
		}))
	}
	deposit(bobID, 10000, "USD")
	deposit(carolID, 5000, "EUR")
	order := func(token, key string, b body) subscription.Intent {
		t.Helper()
		reset()
		o := decode[subscription.Intent](t, c.callWith(t, idem(key), "POST", "orders", token, b, 200))
		reset()
		c.call(t, "POST", "orders/"+o.ID.String()+"/pay-balance", token, nil, 200)
		return o
	}
	first := order(bob, "report-bob-first", body{"kind": "purchase", "version_id": pro.VersionID, "coupon": "WELCOME10"})
	var sub auth.ID
	requireOK(t, c.pool.QueryRow(ctx, "SELECT f.subscription_id FROM fulfillments f WHERE f.order_id=$1", first.ID).Scan(&sub))
	renewed := order(bob, "report-bob-renew", body{"kind": "renew", "version_id": pro.VersionID, "subscription_id": sub})
	order(carol, "report-carol-first", body{"kind": "purchase", "version_id": euro.VersionID})
	c.call(t, "POST", "admin/orders/"+renewed.ID.String()+"/refund", admin, body{"revoke": false, "otp": next()}, 200)
	requireOK(t, c.promo.Sweep(ctx))
	c.call(t, "PUT", "admin/affiliate/settings", admin, body{"withdrawal": true, "otp": next()}, 200)
	reset()
	w := decode[promotion.Withdrawal](t, c.callWith(t, idem("report-alice-w"), "POST", "affiliate/withdrawals", alice, body{"amount": "100", "currency": "USD", "destination": "bank"}, 200))
	c.call(t, "POST", "admin/withdrawals/"+w.ID.String()+"/review", admin, body{"action": "approve", "note": "", "otp": next()}, 200)
	c.call(t, "POST", "admin/withdrawals/"+w.ID.String()+"/review", admin, body{"action": "pay", "note": "", "otp": next()}, 200)

	// 财务日报：USD 收入 900+1000，退款 1000，佣金 180+50−50，打款 100；EUR 收入 500。
	finance := decode[report.Finance](t, c.call(t, "GET", "admin/reports/finance?tz=Asia/Shanghai", admin, nil, 200))
	totals := map[string]report.FinanceDay{}
	for _, d := range finance.Totals {
		totals[d.Currency] = d
	}
	usd, eur := totals["USD"], totals["EUR"]
	if usd.Gross != 1900 || usd.Refunds != 1000 || usd.Net != 900 || usd.PaidOrders != 2 || usd.Deposits != 10000 || usd.Commission != 180 || usd.Payouts != 100 {
		t.Fatalf("USD totals %+v", usd)
	}
	if eur.Gross != 500 || eur.Net != 500 || eur.PaidOrders != 1 || eur.Deposits != 5000 || eur.Commission != 0 || len(finance.Totals) != 2 {
		t.Fatalf("EUR totals %+v", finance.Totals)
	}
	if finance.Zone != "Asia/Shanghai" || finance.Until.Sub(finance.Since) != 30*24*time.Hour {
		t.Fatalf("window %s %s %s", finance.Zone, finance.Since, finance.Until)
	}
	// 按币种复核：报表净收入等于收入科目余额，佣金等于支出科目余额的相反数。
	for cur, d := range totals {
		var revenue, expense int64
		requireOK(t, c.pool.QueryRow(ctx, `SELECT coalesce(sum(e.amount) FILTER (WHERE a.kind='revenue'),0), coalesce(sum(e.amount) FILTER (WHERE a.kind='expense'),0)
			FROM ledger_entries e JOIN ledger_accounts a ON a.id=e.account_id WHERE a.user_id IS NULL AND a.currency=$1`, cur).Scan(&revenue, &expense))
		if d.Net != revenue || d.Commission != -expense {
			t.Fatalf("%s report %+v vs ledger revenue %d expense %d", cur, d, revenue, expense)
		}
	}
	if got := decode[report.Finance](t, c.call(t, "GET", "admin/reports/finance?currency=EUR&from="+today+"&to="+today, admin, nil, 200)); len(got.Days) != 1 || got.Days[0].Gross != 500 {
		t.Fatalf("EUR filter %+v", got)
	}
	for _, q := range []string{"tz=Mars/Base", "tz=UTC%27%3B--", "from=2026-13-01", "from=" + today + "&to=2020-01-01", "from=2025-01-01&to=2026-01-02", "currency=usd"} {
		c.call(t, "GET", "admin/reports/finance?"+q, admin, nil, 400)
	}

	overview := decode[report.Overview](t, c.call(t, "GET", "admin/reports/overview", admin, nil, 200))
	if overview.Users["active"] != 3 || overview.ActiveSubscriptions != 2 || len(overview.Currencies) != 2 || overview.Operations.WithdrawalsOpen != 0 {
		t.Fatalf("overview %+v", overview)
	}
	for _, cur := range overview.Currencies {
		if !cur.Balanced {
			t.Fatalf("%s ledger not balanced", cur.Currency)
		}
		if cur.Currency == "USD" && (cur.Wallet != 10000-900-1000+1000 || cur.Revenue != 900 || cur.Expense != -180 || cur.Commission != 80) {
			t.Fatalf("USD overview %+v", cur)
		}
	}

	// 时区分组：UTC 2026-01-01 17:30 在上海已是 1 月 2 日；区间内无数据的日期补 0。
	exec(t, c.pool, "UPDATE users SET created_at='2026-01-01 17:30:00+00' WHERE email='carol@example.test'")
	activity := func(tz string) []report.ActivityDay {
		return decode[[]report.ActivityDay](t, c.call(t, "GET", "admin/reports/activity?from=2026-01-01&to=2026-01-03&tz="+tz, admin, nil, 200))
	}
	if a := activity("UTC"); len(a) != 3 || a[0].NewUsers != 1 || a[1].NewUsers != 0 {
		t.Fatalf("UTC activity %+v", a)
	}
	if a := activity("Asia/Shanghai"); len(a) != 3 || a[0].NewUsers != 0 || a[1].NewUsers != 1 || a[1].Day != "2026-01-02" {
		t.Fatalf("Shanghai activity %+v", a)
	}
	if a := decode[[]report.ActivityDay](t, c.call(t, "GET", "admin/reports/activity?from="+today+"&to="+today, admin, nil, 200)); len(a) != 1 || a[0].PaidOrders != 3 || a[0].NewUsers != 2 {
		t.Fatalf("today activity %+v", a)
	}

	promo := decode[report.Promotion](t, c.call(t, "GET", "admin/reports/promotion", admin, nil, 200))
	if promo.Referrals != 1 || len(promo.Coupons) != 1 || promo.Coupons[0].Used != 1 || promo.Coupons[0].Discount != 100 {
		t.Fatalf("promotion %+v", promo)
	}
	states := map[string]int64{}
	for _, cm := range promo.Commissions {
		states[cm.State] = cm.Amount
	}
	if states["settled"] != 180 || states["reversed"] != 50 {
		t.Fatalf("commission totals %+v", promo.Commissions)
	}

	// CSV：BOM、表头、公式前缀、键集分页与审计。
	exports := 0
	table := func(path string, status int) ([][]string, string) {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/v1/admin/reports/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+admin)
		rec := httptest.NewRecorder()
		c.handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s got %d %s", path, rec.Code, rec.Body.String())
		}
		if status != 200 {
			return nil, ""
		}
		exports++
		if !bytes.HasPrefix(rec.Body.Bytes(), []byte("\ufeff")) || rec.Header().Get("Content-Type") != "text/csv; charset=utf-8" {
			t.Fatalf("csv headers %v", rec.Header())
		}
		rows, err := csv.NewReader(bytes.NewReader(rec.Body.Bytes()[3:])).ReadAll()
		requireOK(t, err)
		return rows, rec.Header().Get("X-Next-Cursor")
	}
	page, cursor := table("orders.csv?limit=2", 200)
	if len(page) != 3 || page[0][0] != "id" || cursor == "" {
		t.Fatalf("first page %v cursor %q", page, cursor)
	}
	rest, end := table("orders.csv?limit=2&cursor="+cursor, 200)
	if len(rest) != 2 || end != "" || rest[1][6] != "'=CMD()" || rest[1][10] != "EUR" {
		t.Fatalf("second page %v cursor %q", rest, end)
	}
	if rows, _ := table("orders.csv?state=refunded&currency=USD", 200); len(rows) != 2 || rows[1][0] != renewed.ID.String() {
		t.Fatalf("refunded orders %v", rows)
	}
	if rows, _ := table("finance.csv", 200); len(rows) != 3 || rows[0][4] != "net" {
		t.Fatalf("finance csv %v", rows)
	}
	if rows, _ := table("commissions.csv?state=settled", 200); len(rows) != 2 || rows[1][2] != aliceID.String() || rows[1][7] != "180" {
		t.Fatalf("commission csv %v", rows)
	}
	table("orders.csv?limit=5001", 400)
	table("orders.csv?state=bogus", 400)
	table("commissions.csv?currency=eur", 400)
	var audits int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action='report.export'").Scan(&audits))
	if audits != exports {
		t.Fatalf("%d export audits for %d exports", audits, exports)
	}

	// 客服查询用户详情。
	user := decode[report.User](t, c.call(t, "GET", "admin/users/"+bobID.String(), admin, nil, 200))
	if user.Profile.Email != "bob@example.test" || len(user.Subscriptions) != 1 || len(user.Orders) != 2 || user.Orders[0].ID != renewed.ID || user.OpenTickets != 0 {
		t.Fatalf("user detail %+v", user)
	}
	if len(user.Balances) != 1 || user.Balances[0].Balance != 10000-900-1000+1000 {
		t.Fatalf("user balances %+v", user.Balances)
	}
	c.call(t, "GET", "admin/users/"+auth.ID{Bytes: [16]byte{1}, Valid: true}.String(), admin, nil, 404)

	// 业务指标。
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	metrics := rec.Body.String()
	for _, want := range []string{"dtros_business_up 1", `dtros_queue_jobs{state="discarded"}`, `dtros_nodes{status="online"} 0`, "dtros_withdrawals_open 0", "dtros_reconciliations_open 0"} {
		if !strings.Contains(metrics, want) {
			t.Fatalf("metrics missing %q", want)
		}
	}

	for _, path := range []string{"admin/reports/overview", "admin/reports/finance", "admin/users/" + bobID.String()} {
		c.call(t, "GET", path, bob, nil, 401)
	}
	if strings.Contains(c.logs.String(), "bob@example.test") {
		t.Fatal("email leaked into logs")
	}
}
