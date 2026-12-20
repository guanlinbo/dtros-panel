//go:build integration

package tests

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"testing"

	"dtros.panel/backend/internal/auth"
)

func TestAdministration(t *testing.T) {
	c := setup(t)
	email, pw := "waiting@example.test", rand.Text()
	c.service.Review = true
	c.register(t, email, pw)
	c.call(t, "POST", "auth/login", "", body{"email": email, "password": pw}, 401)
	var id auth.ID
	requireOK(t, c.pool.QueryRow(t.Context(), "SELECT id FROM users").Scan(&id))
	provision := func(email string, role auth.ID) (auth.ID, auth.Tokens, string) {
		secretBytes := make([]byte, 20)
		rand.Read(secretBytes)
		secret := base32.StdEncoding.EncodeToString(secretBytes)
		password := rand.Text()
		adminID, err := c.service.ProvisionAdmin(t.Context(), auth.Provision{Email: email, Password: password, Secret: secret, OTP: otpCode(t, secret, -1), Role: role})
		requireOK(t, err)
		login := body{"email": email, "password": password, "otp": "invalid"}
		c.call(t, "POST", "admin/auth/login", "", login, 401)
		login["otp"] = otpCode(t, secret, 0)
		var tokens auth.Tokens
		requireOK(t, json.Unmarshal(c.call(t, "POST", "admin/auth/login", "", login, 200), &tokens))
		c.call(t, "POST", "admin/auth/login", "", login, 401)
		c.call(t, "GET", "user/profile", tokens.Access, nil, 401)
		return adminID, tokens, secret
	}
	_, owner, key := provision("admin@example.test", auth.ID{})
	admin := owner.Access
	// 仅测试库模拟上次动态码在更早的窗口，避免等待真实时钟。
	next := func() string {
		exec(t, c.pool, "UPDATE admins SET last_totp_step=-1 WHERE email='admin@example.test'")
		return otpCode(t, key, 0)
	}
	c.call(t, "GET", "admin/users?status=pending", admin, nil, 200)
	c.call(t, "GET", "admin/roles", admin, nil, 200)
	for _, name := range []string{"", "owner", "bad"} {
		status := 400
		if name == "owner" {
			status = 409
		}
		c.call(t, "POST", "admin/roles", admin, body{"name": name, "permissions": []string{"not.allowed"}, "otp": next()}, status)
	}
	c.call(t, "POST", "admin/users/status", admin, body{"ids": []auth.ID{id}, "action": "invalid", "otp": next()}, 400)
	c.call(t, "POST", "admin/users/status", admin, body{"ids": make([]auth.ID, 101), "action": "ban", "otp": next()}, 400)
	c.call(t, "POST", "admin/users/status", admin, body{"ids": []auth.ID{id}, "action": "approve", "otp": "wrong"}, 401)
	c.call(t, "POST", "admin/users/status", admin, body{"ids": []auth.ID{id, id}, "action": "approve", "otp": next()}, 409)
	c.call(t, "POST", "admin/users/status", admin, body{"ids": []auth.ID{id}, "action": "approve", "otp": next()}, 200)
	user := c.login(t, email, pw, "")
	c.call(t, "POST", "admin/users/status", admin, body{"ids": []auth.ID{id}, "action": "ban", "otp": next()}, 200)
	c.call(t, "GET", "user/profile", user.Access, nil, 401)
	c.call(t, "POST", "auth/refresh", "", body{"refresh_token": user.Refresh}, 401)
	c.call(t, "POST", "admin/users/status", admin, body{"ids": []auth.ID{id}, "action": "unban", "otp": next()}, 200)
	c.call(t, "GET", "user/profile", user.Access, nil, 401)
	c.login(t, email, pw, "")
	var role auth.ID
	requireOK(t, json.Unmarshal(c.call(t, "POST", "admin/roles", admin, body{"name": "review", "permissions": []string{"users.read"}, "otp": next()}, 200), &role))
	readerID, reader, _ := provision("reader@example.test", role)
	c.call(t, "GET", "admin/roles", reader.Access, nil, 403)
	c.call(t, "GET", "admin/users", reader.Access, nil, 200)
	c.call(t, "GET", "admin/audit", reader.Access, nil, 403)
	c.call(t, "POST", "admin/users/status", reader.Access, body{"ids": []auth.ID{id}, "action": "ban", "otp": "wrong"}, 403)
	exec(t, c.pool, "DELETE FROM auth_limits")
	assign := func(action string) {
		c.call(t, "POST", "admin/roles/assign", admin, body{"admin_id": readerID, "action": action, "role_id": role, "otp": next()}, 200)
	}
	assign("revoke")
	c.call(t, "GET", "admin/users", reader.Access, nil, 403)
	assign("grant")
	c.call(t, "GET", "admin/users", reader.Access, nil, 200)
	var events []body
	requireOK(t, json.Unmarshal(c.call(t, "GET", "admin/audit", admin, nil, 200), &events))
	if len(events) != 8 {
		t.Fatalf("audit count: %d", len(events))
	}
	c.call(t, "POST", "admin/auth/refresh", "", body{"refresh_token": owner.Refresh}, 200)
	c.call(t, "POST", "admin/auth/logout", admin, nil, 200)
	c.call(t, "GET", "admin/users", admin, nil, 401)
	c.service.RequireInvite = true
	exec(t, c.pool, "INSERT INTO invites(user_id,code,first_bps,renew_bps) SELECT id,'invitation',100,200 FROM users")
	invitee := "referral@example.test"
	code := c.code(t, invitee, "register", "")
	signup := body{"email": invitee, "password": pw, "code": code}
	c.call(t, "POST", "auth/register", "", signup, 400)
	signup["invite"] = "invitation"
	c.call(t, "POST", "auth/register", "", signup, 200)
	var n int
	requireOK(t, c.pool.QueryRow(t.Context(), "SELECT count(*) FROM referrals").Scan(&n))
	if n != 1 {
		t.Fatal("missing referral")
	}
}
