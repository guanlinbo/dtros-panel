// Package notify 按事件模板生成站内信与邮件通知。通知表即发件箱，业务事务内写入，Worker 异步投递。
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"text/template"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

type ID = auth.ID

// Locale 是当前唯一使用的模板语言。用户语言偏好建模后改为按用户选择。
const Locale = "zh-CN"

// 最多尝试次数与首次退避。第 n 次失败后等待 base*2^(n-1)。
const (
	maxAttempts = 5
	backoff     = time.Minute
	sendBudget  = 11 * time.Second
)

// Mailer 发送纯文本邮件，由进程入口注入 SMTP 实现。
type Mailer interface {
	SendText(ctx context.Context, address, subject, body string) error
}

type Service struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	admin  *auth.Service
	mailer Mailer
}

func New(pool *pgxpool.Pool, admin *auth.Service, mailer Mailer) *Service {
	return &Service{pool, db.New(pool), admin, mailer}
}

var (
	eventPattern  = regexp.MustCompile(`^[a-z]+(\.[a-z_]+)+$`)
	localePattern = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)
)

// render 用载荷执行模板。缺少字段报错，模板只能访问载荷中的字符串。
func render(text string, payload map[string]string) (string, error) {
	t, err := template.New("n").Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err = t.Execute(&buf, payload); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// Emit 在调用方事务内为用户写入事件对应的全部渠道通知。key 为事件唯一键，重复调用不重复写入。
// 没有模板的事件静默跳过，便于运营按需启用。
func Emit(ctx context.Context, q *db.Queries, user ID, event, key string, payload map[string]string) error {
	templates, err := q.EventTemplates(ctx, db.EventTemplatesParams{Event: event, Locale: Locale})
	if err != nil {
		return err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	for _, t := range templates {
		state := "pending"
		if t.Channel == "inbox" {
			state = "sent"
		} else if t.Channel != "email" {
			continue
		}
		_, err = q.AddNotification(ctx, db.AddNotificationParams{UserID: user, TemplateID: t.ID, DedupKey: event + ":" + key + ":" + t.Channel,
			Payload: raw, State: state, Channel: t.Channel})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	return nil
}

type Template struct {
	Event   string `json:"event"`
	Locale  string `json:"locale"`
	Channel string `json:"channel"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// SaveTemplate 新建或覆盖模板。telegram 与 webhook 尚未接入，拒绝创建。
func (s *Service) SaveTemplate(ctx context.Context, a auth.Actor, proof auth.Approval, t Template) (ID, error) {
	var id ID
	if !eventPattern.MatchString(t.Event) || !localePattern.MatchString(t.Locale) || (t.Channel != "email" && t.Channel != "inbox") ||
		len(t.Subject) > 200 || len(t.Body) == 0 || len(t.Body) > 20000 || (t.Channel == "email" && strings.TrimSpace(t.Subject) == "") {
		return id, auth.Invalid
	}
	for _, text := range []string{t.Subject, t.Body} {
		if _, err := template.New("n").Parse(text); err != nil {
			return id, auth.Invalid
		}
	}
	err := s.admin.Manage(ctx, a, proof, "content.manage", "template.save", func(q *db.Queries) (string, error) {
		var err error
		id, err = q.UpsertTemplate(ctx, db.UpsertTemplateParams{Event: t.Event, Locale: t.Locale, Channel: t.Channel, Subject: t.Subject, Body: t.Body})
		return t.Event + "/" + t.Locale + "/" + t.Channel, err
	})
	return id, err
}

func (s *Service) Templates(ctx context.Context, a auth.Actor) ([]db.NotificationTemplate, error) {
	if err := s.admin.Check(ctx, a, "content.manage"); err != nil {
		return nil, err
	}
	return s.q.Templates(ctx)
}

func (s *Service) Deliveries(ctx context.Context, a auth.Actor, state string, cursor ID) ([]db.DeliveriesRow, error) {
	if err := s.admin.Check(ctx, a, "content.manage"); err != nil {
		return nil, err
	}
	switch state {
	case "", "pending", "sent", "failed":
	default:
		return nil, auth.Invalid
	}
	return s.q.Deliveries(ctx, db.DeliveriesParams{State: pgtype.Text{String: state, Valid: state != ""}, CursorID: cursor})
}

type Message struct {
	ID        ID                 `json:"id"`
	CreatedAt pgtype.Timestamptz `json:"created_at"`
	Event     string             `json:"event"`
	Title     string             `json:"title"`
	Body      string             `json:"body"`
	ReadAt    pgtype.Timestamptz `json:"read_at"`
}

type Inbox struct {
	Unread   int64     `json:"unread"`
	Messages []Message `json:"messages"`
}

// Inbox 返回站内信。模板渲染失败的条目以空正文返回，不影响其他条目。
func (s *Service) Inbox(ctx context.Context, user, cursor ID) (Inbox, error) {
	unread, err := s.q.UnreadCount(ctx, user)
	if err != nil {
		return Inbox{}, err
	}
	rows, err := s.q.Inbox(ctx, db.InboxParams{UserID: user, CursorID: cursor})
	out := Inbox{unread, make([]Message, 0, len(rows))}
	for _, r := range rows {
		var payload map[string]string
		_ = json.Unmarshal(r.Payload, &payload)
		title, _ := render(r.Subject, payload)
		body, _ := render(r.Body, payload)
		out.Messages = append(out.Messages, Message{r.ID, r.CreatedAt, r.Event, title, body, r.ReadAt})
	}
	return out, err
}

func (s *Service) Read(ctx context.Context, user, id ID) error {
	n, err := s.q.MarkRead(ctx, db.MarkReadParams{ID: id, UserID: user})
	if err == nil && n == 0 {
		err = auth.NotFound
	}
	return err
}

// Deliver 投递到期邮件，每条使用独立事务并以 SKIP LOCKED 认领，多 Worker 并行不会重复发送同一尝试。
// 每次最多处理 limit 条，返回已处理条数。
func (s *Service) Deliver(ctx context.Context, limit int) (int, error) {
	done := 0
	for done < limit && ctx.Err() == nil {
		// 单封邮件最长 10 秒，剩余时间不足时停止认领，避免发送中途被取消而重复发送。
		if dl, ok := ctx.Deadline(); ok && time.Until(dl) < sendBudget {
			break
		}
		claimed := false
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			n, err := q.LockDueNotification(ctx)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			claimed = true
			return s.attempt(ctx, q, n)
		})
		if err != nil || !claimed {
			return done, err
		}
		done++
	}
	return done, nil
}

func (s *Service) attempt(ctx context.Context, q *db.Queries, n db.LockDueNotificationRow) error {
	attempt := n.Attempts + 1
	fail := func(code string) error {
		if err := q.AddDeliveryAttempt(ctx, db.AddDeliveryAttemptParams{NotificationID: n.ID, Attempt: attempt, ErrorCode: pgtype.Text{String: code, Valid: true}}); err != nil {
			return err
		}
		if attempt >= maxAttempts || code == "recipient_inactive" || code == "render_failed" {
			return q.FinishNotification(ctx, db.FinishNotificationParams{ID: n.ID, State: "failed"})
		}
		return q.Reschedule(ctx, db.RescheduleParams{ID: n.ID, Delay: (backoff << (attempt - 1)).Seconds()})
	}
	if !n.Email.Valid || n.UserStatus.String != "active" {
		return fail("recipient_inactive")
	}
	var payload map[string]string
	if json.Unmarshal(n.Payload, &payload) != nil {
		return fail("render_failed")
	}
	subject, err := render(n.Subject, payload)
	if err != nil {
		return fail("render_failed")
	}
	body, err := render(n.Body, payload)
	if err != nil {
		return fail("render_failed")
	}
	if s.mailer == nil {
		return fail("channel_unavailable")
	}
	if err = s.mailer.SendText(ctx, n.Email.String, subject, body); err != nil {
		return fail("send_failed")
	}
	if err = q.AddDeliveryAttempt(ctx, db.AddDeliveryAttemptParams{NotificationID: n.ID, Attempt: attempt}); err != nil {
		return err
	}
	return q.FinishNotification(ctx, db.FinishNotificationParams{ID: n.ID, State: "sent"})
}

func (s *Service) ReadAll(ctx context.Context, user ID) error { return s.q.MarkAllRead(ctx, user) }
