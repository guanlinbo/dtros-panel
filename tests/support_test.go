//go:build integration

package tests

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/notify"
	"dtros.panel/backend/internal/support"
)

func (c *client) raw(method, path, access string, data []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/"+path, bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, req)
	return w
}

func TestSupport(t *testing.T) {
	c := setup(t)
	ctx := t.Context()
	admin, next := c.owner(t)
	reset := func() { exec(t, c.pool, "DELETE FROM auth_limits") }
	var adminID auth.ID
	requireOK(t, c.pool.QueryRow(ctx, "SELECT id FROM admins LIMIT 1").Scan(&adminID))

	// 模板：只接受 inbox 与 email，语法错误和缺少主题拒绝。
	template := func(channel, subject, text string, status int) {
		c.call(t, "PUT", "admin/notification-templates", admin, body{"event": "ticket.replied", "locale": "zh-CN", "channel": channel, "subject": subject, "body": text, "otp": next()}, status)
	}
	template("telegram", "x", "x", 400)
	template("email", "", "body", 400)
	template("email", "回复", "{{.subject", 400)
	template("inbox", "工单 {{.subject}} 有新回复", "请查看工单 {{.ticket_id}}", 200)
	template("email", "工单回复：{{.subject}}", "您的工单 {{.subject}} 有新回复。", 200)
	template("email", "工单回复：{{.subject}}", "您的工单 {{.subject}} 有新回复，请登录查看。", 200)
	// 迁移会预置其他事件的模板（例如自动续费），这里只统计本测试写入的 ticket.replied。
	var replied int
	for _, tpl := range decode[[]struct{ Event string }](t, c.call(t, "GET", "admin/notification-templates", admin, nil, 200)) {
		if tpl.Event == "ticket.replied" {
			replied++
		}
	}
	if replied != 2 {
		t.Fatalf("%d ticket.replied templates", replied)
	}

	aliceID, alice := c.member(t, "alice@example.test")
	_, bob := c.member(t, "bob@example.test")
	open := func(token, subject string, status int) support.Opened {
		t.Helper()
		reset()
		raw := c.call(t, "POST", "tickets", token, body{"category": "billing", "subject": subject, "priority": "normal", "body": "无法支付\n请帮忙"}, status)
		if status != 200 {
			return support.Opened{}
		}
		return decode[support.Opened](t, raw)
	}
	reset()
	c.call(t, "POST", "tickets", alice, body{"category": "billing", "subject": "x", "priority": "urgent", "body": "b"}, 400)
	c.call(t, "POST", "tickets", alice, body{"category": "billing", "subject": "  ", "priority": "low", "body": "b"}, 400)
	c.call(t, "POST", "tickets", alice, body{"category": "billing", "subject": "a\nb", "priority": "low", "body": "b"}, 400)
	ticket := open(alice, "支付失败", 200)
	tid := ticket.ID.String()
	c.call(t, "GET", "tickets/"+tid, bob, nil, 404)
	reset()
	c.call(t, "POST", "tickets/"+tid+"/messages", bob, body{"body": "hi"}, 404)
	c.call(t, "POST", "tickets/"+tid+"/messages", alice, body{"body": "note", "internal": true}, 400)

	// 客服：内部备注不改变状态、用户不可见；公开回复置为 waiting 并生成通知。
	staff := func(b body, status int) auth.ID {
		t.Helper()
		raw := c.call(t, "POST", "admin/tickets/"+tid+"/messages", admin, b, status)
		if status != 200 {
			return auth.ID{}
		}
		return decode[struct{ ID auth.ID }](t, raw).ID
	}
	note := staff(body{"body": "疑似重复扣款", "internal": true}, 200)
	answer := staff(body{"body": "已为您核实，请重试。"}, 200)
	thread := decode[support.Thread](t, c.call(t, "GET", "tickets/"+tid, alice, nil, 200))
	if len(thread.Messages) != 2 || thread.Ticket.State != "waiting" || !thread.Messages[1].FromStaff || thread.Messages[1].AdminID.Valid {
		t.Fatalf("user thread %+v", thread)
	}
	full := decode[support.Thread](t, c.call(t, "GET", "admin/tickets/"+tid, admin, nil, 200))
	if len(full.Messages) != 3 || !full.Messages[1].Internal || full.Messages[2].AdminID != adminID {
		t.Fatalf("admin thread %+v", full)
	}
	if n := len(decode[[]any](t, c.call(t, "GET", "admin/tickets?state=waiting", admin, nil, 200))); n != 1 {
		t.Fatalf("%d waiting tickets", n)
	}
	c.call(t, "GET", "admin/tickets?state=bogus", admin, nil, 400)

	inbox := func(token string) notify.Inbox {
		t.Helper()
		return decode[notify.Inbox](t, c.call(t, "GET", "notifications", token, nil, 200))
	}
	box := inbox(alice)
	if box.Unread != 1 || len(box.Messages) != 1 || box.Messages[0].Title != "工单 支付失败 有新回复" || box.Messages[0].Body != "请查看工单 "+tid {
		t.Fatalf("inbox %+v", box)
	}
	// 重复事件不重复写入。
	requireOK(t, pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		return notify.Emit(ctx, db.New(tx), aliceID, "ticket.replied", answer.String(), map[string]string{"ticket_id": tid, "subject": "支付失败"})
	}))
	if inbox(alice).Unread != 1 {
		t.Fatal("duplicate event created another notification")
	}
	n, err := c.notices.Deliver(ctx, 10)
	requireOK(t, err)
	if n != 1 || len(c.sent.mail) != 1 || c.sent.mail[0] != "alice@example.test|工单回复：支付失败|您的工单 支付失败 有新回复，请登录查看。" {
		t.Fatalf("delivered %d %q", n, c.sent.mail)
	}
	if n, _ = c.notices.Deliver(ctx, 10); n != 0 {
		t.Fatal("sent notification delivered twice")
	}
	reset()
	c.call(t, "POST", "notifications/"+box.Messages[0].ID.String()+"/read", bob, nil, 404)
	c.call(t, "POST", "notifications/"+box.Messages[0].ID.String()+"/read", alice, nil, 200)
	if inbox(alice).Unread != 0 {
		t.Fatal("read not recorded")
	}

	// 投递失败退避重试，第 5 次失败后置为 failed。
	c.sent.fail = true
	staff(body{"body": "第二次回复"}, 200)
	for range 5 {
		_, err = c.notices.Deliver(ctx, 10)
		requireOK(t, err)
		exec(t, c.pool, "UPDATE notifications SET next_attempt_at=now() WHERE state='pending'")
	}
	failed := decode[[]db.DeliveriesRow](t, c.call(t, "GET", "admin/notifications?state=failed", admin, nil, 200))
	if len(failed) != 1 || failed[0].Attempts != 5 || failed[0].LastError.String != "send_failed" {
		t.Fatalf("failed deliveries %+v", failed)
	}
	var waits int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM delivery_attempts").Scan(&waits))
	if waits != 6 {
		t.Fatalf("%d attempts", waits)
	}
	c.sent.fail = false

	// 分派。
	c.call(t, "POST", "admin/tickets/"+tid+"/assign", admin, body{"assignee_id": auth.ID{Bytes: [16]byte{9}, Valid: true}}, 400)
	c.call(t, "POST", "admin/tickets/"+tid+"/assign", admin, body{"assignee_id": adminID}, 200)
	if n := len(decode[[]any](t, c.call(t, "GET", "admin/tickets?assignee="+adminID.String(), admin, nil, 200))); n != 1 {
		t.Fatal("assignee filter")
	}

	// 附件：内容嗅探、文件名清理、大小与数量限制、30 分钟窗口和访问控制。
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	upload := func(token, path string, data []byte, status int) support.Attachment {
		t.Helper()
		reset()
		w := c.raw("POST", path, token, data)
		if w.Code != status {
			t.Fatalf("upload %s got %d %s, want %d", path, w.Code, w.Body.String(), status)
		}
		if status != 200 {
			return support.Attachment{}
		}
		var v struct{ Data support.Attachment }
		requireOK(t, json.Unmarshal(w.Body.Bytes(), &v))
		return v.Data
	}
	mine := "tickets/" + tid + "/messages/" + ticket.MessageID.String() + "/attachments?filename=../evil%20name.png"
	file := upload(alice, mine, png, 200)
	if file.MediaType != "image/png" || strings.ContainsAny(file.Filename, "/ ") || !strings.HasSuffix(file.Filename, ".png") {
		t.Fatalf("attachment %+v", file)
	}
	upload(alice, mine, []byte("MZ\x90\x00binary"), 400)
	upload(alice, mine, []byte("<html><script>alert(1)</script></html>"), 400)
	upload(alice, mine, bytes.Repeat([]byte("a"), support.MaxAttachment+1), 413)
	upload(alice, mine, []byte("plain text note"), 200)
	upload(alice, mine, png, 200)
	upload(alice, mine, png, 409)
	upload(bob, mine, png, 404)
	upload(alice, "tickets/"+tid+"/messages/"+answer.String()+"/attachments", png, 404)
	internal := upload(admin, "admin/tickets/"+tid+"/messages/"+note.String()+"/attachments", png, 200)
	exec(t, c.pool, "UPDATE ticket_messages SET created_at=now()-interval '31 minutes' WHERE id='"+answer.String()+"'")
	upload(admin, "admin/tickets/"+tid+"/messages/"+answer.String()+"/attachments", png, 409)

	w := c.raw("GET", "tickets/"+tid+"/attachments/"+file.ID.String(), alice, nil)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), png) || w.Header().Get("Content-Type") != "image/png" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("download %d %v", w.Code, w.Header())
	}
	for _, check := range []struct {
		token, path string
		status      int
	}{
		{bob, "tickets/" + tid + "/attachments/" + file.ID.String(), 404},
		{alice, "tickets/" + tid + "/attachments/" + internal.ID.String(), 404},
		{admin, "admin/tickets/" + tid + "/attachments/" + internal.ID.String(), 200},
		{alice, "admin/tickets/" + tid + "/attachments/" + file.ID.String(), 401},
	} {
		if w := c.raw("GET", check.path, check.token, nil); w.Code != check.status {
			t.Fatalf("%s got %d want %d", check.path, w.Code, check.status)
		}
	}
	thread = decode[support.Thread](t, c.call(t, "GET", "tickets/"+tid, alice, nil, 200))
	if len(thread.Messages[0].Attachments) != 3 {
		t.Fatalf("thread attachments %+v", thread.Messages[0].Attachments)
	}

	// 用户追问重新打开，关闭后不能再回复。
	reset()
	c.call(t, "POST", "tickets/"+tid+"/messages", alice, body{"body": "还是不行"}, 200)
	if got := decode[support.Thread](t, c.call(t, "GET", "tickets/"+tid, alice, nil, 200)); got.Ticket.State != "open" {
		t.Fatalf("state after user reply %s", got.Ticket.State)
	}
	c.call(t, "POST", "tickets/"+tid+"/close", alice, nil, 200)
	c.call(t, "POST", "tickets/"+tid+"/close", alice, nil, 409)
	c.call(t, "POST", "tickets/"+tid+"/messages", alice, body{"body": "again"}, 409)
	staff(body{"body": "late"}, 409)
	c.call(t, "POST", "admin/tickets/"+tid+"/close", admin, nil, 409)

	// 每人最多 10 个未关闭工单。
	for i := range 10 {
		open(bob, "问题 "+string(rune('A'+i)), 200)
	}
	open(bob, "第十一个", 409)
	if n := len(decode[[]any](t, c.call(t, "GET", "tickets", bob, nil, 200))); n != 10 {
		t.Fatalf("%d bob tickets", n)
	}

	// 公告：草稿不可见，发布、置顶排序、撤回。
	announce := func(title string, pinned bool) auth.ID {
		return decode[struct{ ID auth.ID }](t, c.call(t, "POST", "admin/announcements", admin, body{"title": title, "body": "正文", "pinned": pinned, "otp": next()}, 200)).ID
	}
	c.call(t, "POST", "admin/announcements", admin, body{"title": "", "body": "x", "pinned": false, "otp": next()}, 400)
	first, pinned := announce("维护通知", false), announce("重要公告", true)
	live := func() []db.LiveAnnouncementsRow {
		return decode[[]db.LiveAnnouncementsRow](t, c.call(t, "GET", "announcements", "", nil, 200))
	}
	if len(live()) != 0 {
		t.Fatal("draft announcement visible")
	}
	c.call(t, "POST", "admin/announcements/"+first.String()+"/publish", admin, body{"expires_at": time.Now().Add(-time.Hour), "otp": next()}, 400)
	c.call(t, "POST", "admin/announcements/"+first.String()+"/publish", admin, body{"expires_at": time.Now().Add(time.Hour), "otp": next()}, 200)
	c.call(t, "POST", "admin/announcements/"+pinned.String()+"/publish", admin, body{"otp": next()}, 200)
	c.call(t, "POST", "admin/announcements/"+first.String()+"/publish", admin, body{"otp": next()}, 409)
	if got := live(); len(got) != 2 || got[0].Title != "重要公告" {
		t.Fatalf("live announcements %+v", got)
	}
	c.call(t, "POST", "admin/announcements/"+pinned.String()+"/withdraw", admin, body{"otp": next()}, 200)
	c.call(t, "POST", "admin/announcements/"+pinned.String()+"/withdraw", admin, body{"otp": next()}, 409)
	if got := live(); len(got) != 1 || got[0].Title != "维护通知" {
		t.Fatalf("after withdraw %+v", got)
	}
	if n := len(decode[[]any](t, c.call(t, "GET", "admin/announcements", admin, nil, 200))); n != 2 {
		t.Fatalf("%d admin announcements", n)
	}

	var audits int
	requireOK(t, c.pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action LIKE 'ticket.%' OR action LIKE 'announcement.%' OR action='template.save'").Scan(&audits))
	if audits != 12 {
		t.Fatalf("%d audit rows", audits)
	}
	if strings.Contains(c.logs.String(), "alice@example.test") || strings.Contains(c.logs.String(), "无法支付") {
		t.Fatal("personal data leaked into logs")
	}
	c.call(t, "GET", "admin/tickets", alice, nil, 401)
}
