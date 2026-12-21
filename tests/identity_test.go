//go:build integration

package tests

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp/totp"
	"go.opentelemetry.io/otel/trace/noop"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/billing"
	"dtros.panel/backend/internal/nodes"
	"dtros.panel/backend/internal/notify"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/platform/database"
	"dtros.panel/backend/internal/platform/httpapi"
	"dtros.panel/backend/internal/platform/keys"
	"dtros.panel/backend/internal/platform/queue"
	"dtros.panel/backend/internal/platform/storage"
	"dtros.panel/backend/internal/portal"
	"dtros.panel/backend/internal/promotion"
	"dtros.panel/backend/internal/redeem"
	"dtros.panel/backend/internal/report"
	"dtros.panel/backend/internal/subscription"
	"dtros.panel/backend/internal/support"
)

type inbox chan string

func (i inbox) Send(_ context.Context, _, _, code string) error { i <- code; return nil }

type client struct {
	handler http.Handler
	mail    inbox
	pool    *pgxpool.Pool
	service *auth.Service
	logs    *bytes.Buffer
	subs    *subscription.Service
	billing *billing.Service
	secret  []byte
	nodes   *nodes.Service
	ring    *keys.Ring
	promo   *promotion.Service
	notices *notify.Service
	sent    *mailbox
	store   *storage.Local
}

// mailbox 记录通知邮件，fail 为真时模拟 SMTP 失败。
type mailbox struct {
	mu   sync.Mutex
	mail []string
	fail bool
}

func (o *mailbox) SendText(_ context.Context, address, subject, body string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail {
		return errors.New("smtp down")
	}
	o.mail = append(o.mail, address+"|"+subject+"|"+body)
	return nil
}

type body = map[string]any

func setup(t *testing.T) *client {
	// API 与 Worker 以运行角色 dtros_api 连接，迁移以 dtros_migrate 执行，与生产权限一致。
	pool := runtimeDatabase(t)
	key := make([]byte, 32)
	rand.Read(key)
	ring, err := keys.Parse(hex.EncodeToString(key))
	requireOK(t, err)
	ch := make(inbox, 20)
	worker, err := queue.New(pool, slog.New(slog.NewTextHandler(io.Discard, nil)), 2, queue.Tasks{Mail: &queue.MailWorker{Ring: ring, Sender: ch}, Sweep: subscription.New(pool).Sweep})
	requireOK(t, err)
	requireOK(t, worker.Start(context.WithoutCancel(t.Context())))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		requireOK(t, worker.Stop(ctx))
	})
	outbox, err := queue.NewOutbox(pool, ring)
	requireOK(t, err)
	service := auth.New(pool, auth.Options{Keys: ring, Mailer: outbox})
	wa, err := webauthn.New(&webauthn.Config{RPID: "localhost", RPDisplayName: "Test", RPOrigins: []string{"http://localhost"}, AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired}})
	requireOK(t, err)
	logs := new(bytes.Buffer)
	api := httpapi.IdentityAPI{External: auth.External{Auth: service, Passkeys: wa}}
	fleet := nodes.New(pool, service, ring, nodes.Options{})
	subs := subscription.New(pool).WithImports(ring).WithCredential(func(key auth.ID) string { return nodes.Credential(ring, key) })
	secret := make([]byte, 32)
	rand.Read(secret)
	promo := promotion.New(pool, service, ring, promotion.Options{FirstBps: 2000, RenewBps: 500, HoldHours: 0})
	pay := billing.New(pool, service, billing.Options{Secrets: map[string][]byte{"mock": secret}, Rewards: promo})
	commerce := httpapi.CommerceAPI{Identity: api, Plans: plan.New(pool, service), Subscriptions: subs}
	payments := httpapi.BillingAPI{Identity: api, Billing: pay}
	dist := t.TempDir()
	requireOK(t, os.WriteFile(filepath.Join(dist, "node-linux-amd64"), []byte("node-binary"), 0o644))
	nodeAPI := httpapi.NodeAPI{Identity: api, Nodes: fleet, Subscriptions: subs, Origin: "https://panel.example.test", Dist: dist}
	store, err := storage.NewLocal(t.TempDir())
	requireOK(t, err)
	sent := &mailbox{}
	notices := notify.New(pool, service, sent)
	help := httpapi.SupportAPI{Identity: api, Support: support.New(pool, service, store), Notify: notices}
	return &client{httpapi.New(slog.New(slog.NewTextHandler(logs, nil)), noop.NewTracerProvider().Tracer("test"), database.Ready(pool), api, httpapi.PortalAPI{Identity: api, Portal: portal.New(pool, service, false)}, commerce, payments, nodeAPI, httpapi.PromotionAPI{Identity: api, Promotion: promo, Redeem: redeem.New(pool, service)}, help, httpapi.ReportAPI{Identity: api, Reports: report.New(pool, service)}), ch, pool, service, logs, subs, pay, secret, fleet, ring, promo, notices, sent, store}
}

func (c *client) request(method, path, access string, payload body) *httptest.ResponseRecorder {
	return c.requestWith(nil, method, path, access, payload)
}

func (c *client) requestWith(headers http.Header, method, path, access string, payload body) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if payload != nil {
		_ = json.NewEncoder(&buf).Encode(payload)
	}
	req := httptest.NewRequest(method, "/api/v1/"+path, &buf)
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header[k] = v
	}
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, req)
	return w
}

func (c *client) call(t *testing.T, method, path, access string, payload body, expected int) json.RawMessage {
	t.Helper()
	return c.callWith(t, nil, method, path, access, payload, expected)
}

func (c *client) callWith(t *testing.T, headers http.Header, method, path, access string, payload body, expected int) json.RawMessage {
	t.Helper()
	w := c.requestWith(headers, method, path, access, payload)
	var v struct {
		Code    string          `json:"code"`
		Data    json.RawMessage `json:"data"`
		Request string          `json:"request_id"`
	}
	requireOK(t, json.Unmarshal(w.Body.Bytes(), &v))
	if w.Code != expected || v.Request == "" || v.Request != w.Header().Get("X-Request-ID") {
		t.Fatalf("%s %s got %d (%s), want %d", method, path, w.Code, v.Code, expected)
	}
	return v.Data
}
func (c *client) code(t *testing.T, address, purpose, access string) string {
	t.Helper()
	path := "auth/code"
	input := body{"purpose": purpose, "email": address}
	if purpose == "change" {
		path = "user/email/code"
		delete(input, "purpose")
	}
	c.call(t, "POST", path, access, input, 200)
	select {
	case v := <-c.mail:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("no email")
		return ""
	}
}
func (c *client) login(t *testing.T, email, password, otp string) auth.Tokens {
	t.Helper()
	var tokens auth.Tokens
	requireOK(t, json.Unmarshal(c.call(t, "POST", "auth/login", "", body{"email": email, "password": password, "otp": otp}, 200), &tokens))
	return tokens
}
func (c *client) register(t *testing.T, email, password string) {
	t.Helper()
	code := c.code(t, email, "register", "")
	c.call(t, "POST", "auth/register", "", body{"email": email, "password": password, "code": code}, 200)
}

func TestIdentity(t *testing.T) {
	c := setup(t)
	email := "owner@example.test"
	password := rand.Text()
	code := c.code(t, email, "register", "")
	c.call(t, "POST", "auth/code", "", body{"email": email, "purpose": "register"}, 429)
	c.call(t, "POST", "auth/register", "", body{"email": email, "password": password, "code": "abcdefgh"}, 401)
	input := body{"email": email, "password": password, "code": code}
	results := make(chan int, 2)
	for range 2 {
		go func() { results <- c.request("POST", "auth/register", "", input).Code }()
	}
	if a, b := <-results, <-results; a+b != 601 {
		t.Fatalf("registration race: %d %d", a, b)
	}
	c.call(t, "POST", "auth/login", "", body{"email": email, "password": "bad"}, 401)
	c.call(t, "POST", "auth/login", "", body{"email": email, "password": password, "extra": 1}, 400)
	c.call(t, "GET", "user/profile", "", nil, 401)
	tok := c.login(t, email, password, "")
	c.call(t, "GET", "admin/users", tok.Access, nil, 401)
	c.call(t, "PATCH", "user/profile", tok.Access, body{"display_name": "测试"}, 200)
	raw := c.call(t, "GET", "user/profile", tok.Access, nil, 200)
	if !bytes.Contains(raw, []byte("测试")) || bytes.Contains(raw, []byte("password")) {
		t.Fatal("profile")
	}
	c.call(t, "GET", "user/login-history", tok.Access, nil, 200)
	c.call(t, "GET", "devices", tok.Access, nil, 200)
	c.call(t, "GET", "devices?cursor=bad", tok.Access, nil, 400)
	c.register(t, "second@example.test", password)
	other := c.login(t, "second@example.test", password, "")
	namePath := "devices/" + tok.Session.String()
	c.call(t, "PATCH", namePath, other.Access, body{"device_label": "Other"}, 404)
	c.call(t, "PATCH", namePath, tok.Access, body{"device_label": "  "}, 400)
	c.call(t, "PATCH", namePath, tok.Access, body{"device_label": "Home\nPC"}, 400)
	c.call(t, "PATCH", namePath, tok.Access, body{"device_label": "  家用电脑 "}, 200)
	if !bytes.Contains(c.call(t, "GET", "devices", tok.Access, nil, 200), []byte("家用电脑")) {
		t.Fatal("missing device name")
	}
	c.call(t, "POST", "devices/revoke", other.Access, body{"session_id": tok.Session}, 401)
	c.call(t, "GET", "user/profile", tok.Access, nil, 200)
	c.call(t, "POST", "admin/auth/refresh", "", body{"refresh_token": tok.Refresh}, 401)
	// 同一原始令牌竞争时仅一次轮换成功，另一请求撤销整条会话链。
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { responses <- c.request("POST", "auth/refresh", "", body{"refresh_token": tok.Refresh}) }()
	}
	var next auth.Tokens
	count := 0
	for range 2 {
		w := <-responses
		if w.Code == 200 {
			var data struct{ Data auth.Tokens }
			requireOK(t, json.Unmarshal(w.Body.Bytes(), &data))
			next = data.Data
			count++
		} else if w.Code != 401 {
			t.Fatalf("rotation %d", w.Code)
		}
	}
	if count != 1 || next.Refresh == "" || next.Refresh == tok.Refresh {
		t.Fatal("rotation race")
	}
	c.call(t, "POST", "auth/refresh", "", body{"refresh_token": next.Refresh}, 401)
	c.call(t, "GET", "user/profile", next.Access, nil, 401)
	tok = c.login(t, email, password, "")
	second := c.login(t, email, password, "")
	c.call(t, "POST", "devices/revoke", tok.Access, body{"session_id": second.Session}, 200)
	c.call(t, "GET", "user/profile", second.Access, nil, 401)
	c.call(t, "POST", "auth/logout-all", tok.Access, nil, 200)
	c.call(t, "GET", "user/profile", tok.Access, nil, 401)
	if strings.Contains(c.logs.String(), password) || strings.Contains(c.logs.String(), email) || strings.Contains(c.logs.String(), code) || strings.Contains(c.logs.String(), next.Refresh) {
		t.Fatal("credential logged")
	}
	exec(t, c.pool, "DELETE FROM auth_limits")
	reset := c.code(t, email, "reset", "")
	newPassword := rand.Text()
	c.call(t, "POST", "auth/reset", "", body{"email": email, "password": newPassword, "code": reset}, 200)
	c.call(t, "POST", "auth/reset", "", body{"email": email, "password": newPassword, "code": reset}, 401)
	tok = c.login(t, email, newPassword, "")
	newEmail := "new@example.test"
	code = c.code(t, newEmail, "change", tok.Access)
	c.call(t, "POST", "user/email", tok.Access, body{"email": newEmail, "code": code, "password": newPassword}, 200)
	c.call(t, "GET", "user/profile", tok.Access, nil, 401)
	tok = c.login(t, newEmail, newPassword, "")
	c.call(t, "POST", "user/password", tok.Access, body{"password": newPassword, "new_password": password}, 200)
	tok = c.login(t, newEmail, password, "")
	c.call(t, "POST", "user/close", tok.Access, body{"password": password}, 200)
	c.call(t, "POST", "auth/login", "", body{"email": newEmail, "password": password}, 401)
}

func otpCode(t *testing.T, secret string, offset int) string {
	t.Helper()
	v, err := totp.GenerateCode(secret, time.Now().Add(time.Duration(offset)*30*time.Second))
	requireOK(t, err)
	return v
}

func TestFactors(t *testing.T) {
	c := setup(t)
	email, password := "mfa@example.test", rand.Text()
	c.register(t, email, password)
	tok := c.login(t, email, password, "")
	var setup auth.Enrollment
	requireOK(t, json.Unmarshal(c.call(t, "POST", "user/totp/begin", tok.Access, nil, 200), &setup))
	u, err := url.Parse(setup.URI)
	requireOK(t, err)
	secret := u.Query().Get("secret")
	code := otpCode(t, secret, 0)
	var recovery []string
	requireOK(t, json.Unmarshal(c.call(t, "POST", "user/totp/enable", tok.Access, body{"password": password, "otp": code, "challenge": setup.Challenge}, 200), &recovery))
	if len(recovery) != 10 {
		t.Fatal("expected recovery codes")
	}
	c.call(t, "GET", "user/profile", tok.Access, nil, 401)
	c.call(t, "POST", "auth/login", "", body{"email": email, "password": password, "otp": code}, 401)
	c.call(t, "POST", "auth/login", "", body{"email": email, "password": password}, 401)
	tok = c.login(t, email, password, recovery[0])
	c.call(t, "POST", "auth/login", "", body{"email": email, "password": password, "otp": recovery[0]}, 401)
	c.call(t, "POST", "user/totp/disable", tok.Access, body{"password": password, "otp": recovery[1]}, 200)
	tok = c.login(t, email, password, "")
	c.call(t, "POST", "auth/logout", tok.Access, nil, 200)
	c.call(t, "GET", "user/profile", tok.Access, nil, 401)
}
