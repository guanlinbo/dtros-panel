// Package support 实现工单、附件与公告。
package support

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/notify"
	"dtros.panel/backend/internal/platform/storage"
)

type ID = auth.ID

const maxOpenTickets = 10

type Service struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	admin *auth.Service
	store storage.Store
}

// New 创建服务。store 为空时附件上传返回服务不可用。
func New(pool *pgxpool.Pool, admin *auth.Service, store storage.Store) *Service {
	return &Service{pool, db.New(pool), admin, store}
}

func (s *Service) tx(ctx context.Context, fn func(*db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(s.q.WithTx(tx)) })
}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.NotFound
	}
	return err
}

func text(s string, limit int) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= limit &&
		strings.IndexFunc(s, func(r rune) bool { return r < 32 && r != '\n' && r != '\t' && r != '\r' || r == 127 }) < 0
}

func activeUser(ctx context.Context, q *db.Queries, user ID) error {
	u, err := q.LockUser(ctx, user)
	if err != nil {
		return missing(err)
	}
	if u.Status != "active" || !u.VerifiedAt.Valid {
		return auth.Forbidden
	}
	return nil
}

type NewTicket struct {
	RefundOrderID ID     `json:"refund_order_id"`
	Category      string `json:"category"`
	Subject       string `json:"subject"`
	Priority      string `json:"priority"`
	Body          string `json:"body"`
}

type Opened struct {
	ID        ID `json:"id"`
	MessageID ID `json:"message_id"`
}

func (s *Service) Open(ctx context.Context, user ID, t NewTicket) (Opened, error) {
	var out Opened
	if !text(t.Category, 32) || strings.ContainsAny(t.Category, "\r\n\t") || !text(t.Subject, 120) || strings.ContainsAny(t.Subject, "\r\n") ||
		!text(t.Body, 10000) || (t.Priority != "low" && t.Priority != "normal" && t.Priority != "high") {
		return out, auth.Invalid
	}
	err := s.tx(ctx, func(q *db.Queries) error {
		if err := activeUser(ctx, q, user); err != nil {
			return err
		}
		if t.RefundOrderID.Valid {
			if t.Category != "refund" {
				return auth.Invalid
			}
			order, err := q.LockOrder(ctx, db.LockOrderParams{ID: t.RefundOrderID, UserID: user})
			if err != nil {
				return missing(err)
			}
			if order.State != "completed" || order.Kind == "deposit" {
				return auth.Conflict
			}
		}
		n, err := q.OpenTicketCount(ctx, user)
		if err != nil {
			return err
		}
		if n >= maxOpenTickets {
			return auth.Conflict
		}
		ticket, err := q.AddTicket(ctx, db.AddTicketParams{RefundOrderID: t.RefundOrderID, UserID: user, Category: t.Category, Subject: t.Subject, Priority: t.Priority})
		if err != nil {
			return err
		}
		m, err := q.AddTicketMessage(ctx, db.AddTicketMessageParams{TicketID: ticket.ID, UserID: user, Body: t.Body})
		out = Opened{ticket.ID, m.ID}
		return err
	})
	return out, err
}

func (s *Service) Tickets(ctx context.Context, user, cursor ID) ([]db.Ticket, error) {
	return s.q.UserTickets(ctx, db.UserTicketsParams{UserID: user, CursorID: cursor})
}

type Attachment struct {
	ID        ID                 `json:"id"`
	CreatedAt pgtype.Timestamptz `json:"created_at"`
	MessageID ID                 `json:"message_id"`
	Size      int64              `json:"size_bytes"`
	MediaType string             `json:"media_type"`
	Filename  string             `json:"filename"`
}

type Message struct {
	ID          ID                 `json:"id"`
	CreatedAt   pgtype.Timestamptz `json:"created_at"`
	FromStaff   bool               `json:"from_staff"`
	AdminID     ID                 `json:"admin_id,omitzero"`
	Internal    bool               `json:"internal"`
	Body        string             `json:"body"`
	Attachments []Attachment       `json:"attachments"`
}

type Thread struct {
	Ticket   db.Ticket `json:"ticket"`
	Messages []Message `json:"messages"`
}

func (s *Service) thread(ctx context.Context, t db.Ticket, staff bool) (Thread, error) {
	rows, err := s.q.TicketMessages(ctx, db.TicketMessagesParams{TicketID: t.ID, Staff: staff})
	if err != nil {
		return Thread{}, err
	}
	files, err := s.q.TicketAttachments(ctx, db.TicketAttachmentsParams{TicketID: t.ID, Staff: staff})
	if err != nil {
		return Thread{}, err
	}
	byMessage := map[ID][]Attachment{}
	for _, f := range files {
		byMessage[f.MessageID] = append(byMessage[f.MessageID], Attachment{f.ID, f.CreatedAt, f.MessageID, f.SizeBytes, f.MediaType, f.Filename})
	}
	out := Thread{t, make([]Message, 0, len(rows))}
	for _, m := range rows {
		msg := Message{ID: m.ID, CreatedAt: m.CreatedAt, FromStaff: m.AdminID.Valid, Internal: m.Internal, Body: m.Body, Attachments: byMessage[m.ID]}
		if msg.Attachments == nil {
			msg.Attachments = []Attachment{}
		}
		// 用户侧不暴露具体客服账号。
		if staff {
			msg.AdminID = m.AdminID
		}
		out.Messages = append(out.Messages, msg)
	}
	return out, nil
}

func (s *Service) Ticket(ctx context.Context, user, id ID) (Thread, error) {
	t, err := s.q.FindTicket(ctx, id)
	if err != nil || t.UserID != user {
		return Thread{}, auth.NotFound
	}
	return s.thread(ctx, t, false)
}

// Reply 追加用户消息并把工单置为 open。关闭的工单不能回复。
func (s *Service) Reply(ctx context.Context, user, id ID, body string) (ID, error) {
	var out ID
	if !text(body, 10000) {
		return out, auth.Invalid
	}
	err := s.tx(ctx, func(q *db.Queries) error {
		if err := activeUser(ctx, q, user); err != nil {
			return err
		}
		t, err := q.LockUserTicket(ctx, db.LockUserTicketParams{ID: id, UserID: user})
		if err != nil {
			return missing(err)
		}
		if t.State == "closed" {
			return auth.Conflict
		}
		m, err := q.AddTicketMessage(ctx, db.AddTicketMessageParams{TicketID: t.ID, UserID: user, Body: body})
		if err != nil {
			return err
		}
		out = m.ID
		return q.SetTicketState(ctx, db.SetTicketStateParams{ID: t.ID, State: "open"})
	})
	return out, err
}

func (s *Service) Close(ctx context.Context, user, id ID) error {
	return s.tx(ctx, func(q *db.Queries) error {
		t, err := q.LockUserTicket(ctx, db.LockUserTicketParams{ID: id, UserID: user})
		if err != nil {
			return missing(err)
		}
		if t.State == "closed" {
			return auth.Conflict
		}
		return q.SetTicketState(ctx, db.SetTicketStateParams{ID: t.ID, State: "closed"})
	})
}

func (s *Service) AdminTickets(ctx context.Context, a auth.Actor, state string, assignee, cursor ID) ([]db.Ticket, error) {
	if err := s.admin.Check(ctx, a, "support.manage"); err != nil {
		return nil, err
	}
	switch state {
	case "", "open", "waiting", "closed":
	default:
		return nil, auth.Invalid
	}
	return s.q.AdminTickets(ctx, db.AdminTicketsParams{State: pgtype.Text{String: state, Valid: state != ""}, Assignee: assignee, CursorID: cursor})
}

func (s *Service) AdminTicket(ctx context.Context, a auth.Actor, id ID) (Thread, error) {
	if err := s.admin.Check(ctx, a, "support.manage"); err != nil {
		return Thread{}, err
	}
	t, err := s.q.FindTicket(ctx, id)
	if err != nil {
		return Thread{}, missing(err)
	}
	return s.thread(ctx, t, true)
}

// AdminReply 追加客服消息。公开回复把工单置为 waiting 并通知用户，内部备注不改变状态也不通知。
func (s *Service) AdminReply(ctx context.Context, a auth.Actor, request string, id ID, body string, internal bool) (ID, error) {
	var out ID
	if !text(body, 10000) {
		return out, auth.Invalid
	}
	action := "ticket.reply"
	if internal {
		action = "ticket.note"
	}
	err := s.admin.Act(ctx, a, request, "support.manage", action, func(q *db.Queries) (string, error) {
		t, err := q.LockTicket(ctx, id)
		if err != nil {
			return "", missing(err)
		}
		if t.State == "closed" {
			return "", auth.Conflict
		}
		m, err := q.AddTicketMessage(ctx, db.AddTicketMessageParams{TicketID: t.ID, AdminID: a.ID, Internal: internal, Body: body})
		if err != nil {
			return "", err
		}
		out = m.ID
		if internal {
			return t.ID.String(), q.TouchTicket(ctx, t.ID)
		}
		if err = q.SetTicketState(ctx, db.SetTicketStateParams{ID: t.ID, State: "waiting"}); err != nil {
			return "", err
		}
		return t.ID.String(), notify.Emit(ctx, q, t.UserID, "ticket.replied", m.ID.String(), map[string]string{"ticket_id": t.ID.String(), "subject": t.Subject})
	})
	return out, err
}

// Assign 把工单分派给持有 support.manage 的管理员，传空 ID 表示取消分派。
func (s *Service) Assign(ctx context.Context, a auth.Actor, request string, id, assignee ID) error {
	return s.admin.Act(ctx, a, request, "support.manage", "ticket.assign", func(q *db.Queries) (string, error) {
		if _, err := q.LockTicket(ctx, id); err != nil {
			return "", missing(err)
		}
		if assignee.Valid {
			ok, err := q.Allowed(ctx, db.AllowedParams{AdminID: assignee, Code: "support.manage"})
			if err != nil {
				return "", err
			}
			if !ok {
				return "", auth.Invalid
			}
		}
		return id.String(), q.AssignTicket(ctx, db.AssignTicketParams{ID: id, AssigneeID: assignee})
	})
}

func (s *Service) AdminClose(ctx context.Context, a auth.Actor, request string, id ID) error {
	return s.admin.Act(ctx, a, request, "support.manage", "ticket.close", func(q *db.Queries) (string, error) {
		t, err := q.LockTicket(ctx, id)
		if err != nil {
			return "", missing(err)
		}
		if t.State == "closed" {
			return "", auth.Conflict
		}
		return id.String(), q.SetTicketState(ctx, db.SetTicketStateParams{ID: id, State: "closed"})
	})
}
