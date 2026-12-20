//go:build integration

package tests

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"testing"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/portal"
)

func TestPortal(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	user, member := c.member(t, "portal@example.test")
	_, other := c.member(t, "other@example.test")
	svc := portal.New(c.pool, c.service, false)
	var cursor auth.ID
	a := auth.Actor{ID: user}
	_, err := svc.Me(ctx, a)
	expect(t, err, auth.Forbidden)
	_, err = svc.Orders(ctx, a, cursor, "")
	expect(t, err, auth.Forbidden)
	_, err = svc.Staff(ctx, a, cursor)
	expect(t, err, auth.Forbidden)
	_, err = svc.Subscriptions(ctx, a, cursor, "")
	expect(t, err, auth.Forbidden)
	initial := decode[portal.Site](t, c.call(t, "GET", "site", "", nil, 200))
	if initial.Google || initial.Revision != 0 || initial.Name == "" {
		t.Fatal("defaults")
	}
	c.call(t, "GET", "admin/me", member, nil, 401)
	c.call(t, "GET", "admin/me", admin, nil, 200)
	c.call(t, "GET", "admin/admins", admin, nil, 200)
	b := body{"name": "Portal", "downloads": []body{{"url": "http://unsafe.example", "name": "a", "platform": "demo"}}, "articles": []body{}, "revision": 0, "otp": next()}
	c.call(t, "PUT", "admin/site", admin, b, 400)
	b["downloads"] = []body{{"url": "https://example.test/client", "name": "app", "platform": "desktop"}}
	b["articles"] = []body{{"title": "Title", "id": "abc", "body": "Plain text"}}
	c.call(t, "PUT", "admin/site", admin, b, 200)
	b["otp"] = next()
	c.call(t, "PUT", "admin/site", admin, b, 409)
	b["revision"] = 1
	b["name"] = "Updated"
	c.call(t, "PUT", "admin/site", admin, b, 200)
	updated := decode[portal.Site](t, c.call(t, "GET", "site", "", nil, 200))
	if updated.Revision != 2 || updated.Name != "Updated" || len(updated.Articles) != 1 || len(updated.Downloads) != 1 {
		t.Fatal("content")
	}
	bad := updated.Content
	bad.Articles = append(bad.Articles, bad.Articles[0])
	expect(t, svc.Save(ctx, a, auth.Approval{}, 1, bad), auth.Invalid)
	expect(t, svc.Save(ctx, a, auth.Approval{}, 1, portal.Content{}), auth.Invalid)
	var writes int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action='site.update'").Scan(&writes))
	if writes != 2 {
		t.Fatal("audit")
	}
	order, err := c.billing.Deposit(ctx, user, "portal-order", 470, "USD")
	requireOK(t, err)
	summary := "orders/" + order.ID.String() + "/summary"
	c.call(t, "GET", summary, other, nil, 404)
	result := decode[struct{ Subtotal string }](t, c.call(t, "GET", summary, member, nil, 200))
	if result.Subtotal != "470" {
		t.Fatal("summary")
	}
	c.call(t, "GET", "admin/orders?state=pending", admin, nil, 200)
	trial := decode[plan.Published](t, c.call(t, "POST", "admin/plans", admin, body{"name": "Trial", "period": "trial", "period_count": 1, "price": "0", "currency": "USD", "quota_bytes": "100", "device_limit": 1, "rate_bps": "0", "reset_rule": "none", "otp": next()}, 200))
	c.call(t, "PATCH", "admin/plans/"+trial.PlanID.String(), admin, body{"public": true, "sort_weight": 0, "stock": nil, "otp": next()}, 200)
	sub, err := c.subs.Trial(ctx, user, trial.VersionID)
	requireOK(t, err)
	path := "subscriptions/" + sub.String() + "/nodes"
	c.call(t, "GET", path, other, nil, 404)
	c.call(t, "GET", path, member, nil, 200)
	c.call(t, "GET", "admin/subscriptions?state=active", admin, nil, 200)
	c.call(t, "POST", "notifications/read-all", member, nil, 200)
	c.call(t, "POST", "notifications/read-all", member, nil, 200)
}

func TestBrowserSession(t *testing.T) {
	c := setup(t)
	pw := rand.Text()
	email := "browser@example.test"
	c.register(t, email, pw)
	headers := http.Header{}
	headers.Set("X-DTROS-Session", "remember")
	rec := c.requestWith(headers, "POST", "auth/login", "", body{"email": email, "password": pw})
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	var result struct{ Data auth.Tokens }
	requireOK(t, json.Unmarshal(rec.Body.Bytes(), &result))
	if result.Data.Refresh != "" || result.Data.Access == "" {
		t.Fatal("token transport")
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].MaxAge == 0 || cookies[0].Path != "/api/v1/auth/refresh" {
		t.Fatal("cookie attributes")
	}
	headers.Set("Cookie", cookies[0].Name+"="+cookies[0].Value)
	headers.Set("Sec-Fetch-Site", "cross-site")
	c.callWith(t, headers, "POST", "auth/refresh", "", body{}, 403)
	headers.Del("Sec-Fetch-Site")
	c.callWith(t, headers, "POST", "admin/auth/refresh", "", body{}, 400)
	c.callWith(t, headers, "POST", "auth/refresh", "", body{"refresh_token": "bad"}, 400)
	fresh := c.requestWith(headers, "POST", "auth/refresh", "", body{})
	if fresh.Code != 200 || len(fresh.Result().Cookies()) != 1 || fresh.Result().Cookies()[0].Value == cookies[0].Value {
		t.Fatal("cookie rotation")
	}
	requireOK(t, json.Unmarshal(fresh.Body.Bytes(), &result))
	logout := c.requestWith(headers, "POST", "auth/logout", result.Data.Access, nil)
	if logout.Code != 200 || logout.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("cookie removal")
	}
	c.call(t, "GET", "user/profile", result.Data.Access, nil, 401)
}
