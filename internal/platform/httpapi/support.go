package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/notify"
	"dtros.panel/backend/internal/support"
)

// SupportAPI 挂载工单、附件、公告与通知接口。
type SupportAPI struct {
	Identity IdentityAPI
	Support  *support.Service
	Notify   *notify.Service
}

type replyRequest struct {
	Body     string `json:"body"`
	Internal bool   `json:"internal"`
}

type assignRequest struct {
	AssigneeID auth.ID `json:"assignee_id"`
}

type announcementRequest struct {
	support.NewAnnouncement
	OTP string `json:"otp"`
}

type publishRequest struct {
	ExpiresAt pgtype.Timestamptz `json:"expires_at"`
	OTP       string             `json:"otp"`
}

type templateRequest struct {
	notify.Template
	OTP string `json:"otp"`
}

// upload 以原始请求体接收附件，文件名来自 filename 查询参数。
func (api SupportAPI) upload(level access) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		x, err := api.Identity.prepare(ctx, r, level)
		if err != nil {
			failure(w, err)
			return
		}
		ticket, err := pathID(x, "ticket")
		if err != nil {
			failure(w, err)
			return
		}
		message, err := pathID(x, "message")
		if err != nil {
			failure(w, err)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, support.MaxAttachment+1))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if !errors.As(err, &tooLarge) {
				err = auth.Invalid
			}
			failure(w, err)
			return
		}
		if len(data) > support.MaxAttachment {
			reply(w, 413, "too_large")
			return
		}
		out, err := api.Support.Upload(ctx, x.actor, ticket, message, r.URL.Query().Get("filename"), data)
		if err != nil {
			failure(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Code      string             `json:"code"`
			RequestID string             `json:"request_id"`
			Data      support.Attachment `json:"data"`
		}{"ok", w.Header().Get("X-Request-ID"), out})
	}
}

// download 以附件方式返回文件，禁止浏览器嗅探和内联渲染。
func (api SupportAPI) download(level access) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		x, err := api.Identity.prepare(ctx, r, level)
		if err != nil {
			failure(w, err)
			return
		}
		ticket, err := pathID(x, "ticket")
		if err != nil {
			failure(w, err)
			return
		}
		id, err := pathID(x, "attachment")
		if err != nil {
			failure(w, err)
			return
		}
		f, err := api.Support.Download(ctx, x.actor, ticket, id)
		if err != nil {
			failure(w, err)
			return
		}
		defer func() { _ = f.Body.Close() }()
		h := w.Header()
		h.Set("Content-Type", f.MediaType)
		h.Set("Content-Length", strconv.FormatInt(f.Size, 10))
		h.Set("Content-Disposition", `attachment; filename="`+f.Filename+`"`)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.WriteHeader(200)
		_, _ = io.Copy(w, f.Body)
	}
}

func (api SupportAPI) Mount(r chi.Router) {
	id, s, n := api.Identity, api.Support, api.Notify
	approved := func(x call, otp string, fn func(auth.Approval) (any, error)) (any, error) {
		p, err := approval(x, otp)
		if err != nil {
			return nil, err
		}
		return fn(p)
	}
	ticketID := func(x call) (auth.ID, error) { return pathID(x, "ticket") }

	r.Post("/api/v1/tickets", endpoint(id, user, func(ctx context.Context, x call, in support.NewTicket) (any, error) {
		return s.Open(ctx, x.actor.ID, in)
	}))
	r.Get("/api/v1/tickets", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Tickets(ctx, x.actor.ID, x.cursor)
	}))
	r.Get("/api/v1/tickets/{ticket}", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		t, err := ticketID(x)
		if err != nil {
			return nil, err
		}
		return s.Ticket(ctx, x.actor.ID, t)
	}))
	r.Post("/api/v1/tickets/{ticket}/messages", endpoint(id, user, func(ctx context.Context, x call, in replyRequest) (any, error) {
		t, err := ticketID(x)
		if err != nil || in.Internal {
			return nil, auth.Invalid
		}
		m, err := s.Reply(ctx, x.actor.ID, t, in.Body)
		return created{m}, err
	}))
	r.Post("/api/v1/tickets/{ticket}/close", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		t, err := ticketID(x)
		if err != nil {
			return nil, err
		}
		return nil, s.Close(ctx, x.actor.ID, t)
	}))
	r.Post("/api/v1/tickets/{ticket}/messages/{message}/attachments", api.upload(user))
	r.Get("/api/v1/tickets/{ticket}/attachments/{attachment}", api.download(user))

	r.Get("/api/v1/admin/tickets", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		q := x.http.URL.Query()
		var assignee auth.ID
		if raw := q.Get("assignee"); raw != "" {
			if err := assignee.Scan(raw); err != nil {
				return nil, auth.Invalid
			}
		}
		return s.AdminTickets(ctx, x.actor, q.Get("state"), assignee, x.cursor)
	}))
	r.Get("/api/v1/admin/tickets/{ticket}", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		t, err := ticketID(x)
		if err != nil {
			return nil, err
		}
		return s.AdminTicket(ctx, x.actor, t)
	}))
	r.Post("/api/v1/admin/tickets/{ticket}/messages", endpoint(id, administrator, func(ctx context.Context, x call, in replyRequest) (any, error) {
		t, err := ticketID(x)
		if err != nil {
			return nil, err
		}
		m, err := s.AdminReply(ctx, x.actor, x.request, t, in.Body, in.Internal)
		return created{m}, err
	}))
	r.Post("/api/v1/admin/tickets/{ticket}/assign", endpoint(id, administrator, func(ctx context.Context, x call, in assignRequest) (any, error) {
		t, err := ticketID(x)
		if err != nil {
			return nil, err
		}
		return nil, s.Assign(ctx, x.actor, x.request, t, in.AssigneeID)
	}))
	r.Post("/api/v1/admin/tickets/{ticket}/close", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		t, err := ticketID(x)
		if err != nil {
			return nil, err
		}
		return nil, s.AdminClose(ctx, x.actor, x.request, t)
	}))
	r.Post("/api/v1/admin/tickets/{ticket}/messages/{message}/attachments", api.upload(administrator))
	r.Get("/api/v1/admin/tickets/{ticket}/attachments/{attachment}", api.download(administrator))

	r.Get("/api/v1/announcements", endpoint(id, public, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Announcements(ctx)
	}))
	r.Get("/api/v1/admin/announcements", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.AdminAnnouncements(ctx, x.actor, x.cursor)
	}))
	r.Post("/api/v1/admin/announcements", endpoint(id, administrator, func(ctx context.Context, x call, in announcementRequest) (any, error) {
		return approved(x, in.OTP, func(p auth.Approval) (any, error) {
			a, err := s.AddAnnouncement(ctx, x.actor, p, in.NewAnnouncement)
			return created{a}, err
		})
	}))
	r.Post("/api/v1/admin/announcements/{announcement}/publish", endpoint(id, administrator, func(ctx context.Context, x call, in publishRequest) (any, error) {
		a, err := pathID(x, "announcement")
		if err != nil {
			return nil, err
		}
		return approved(x, in.OTP, func(p auth.Approval) (any, error) { return nil, s.Publish(ctx, x.actor, p, a, in.ExpiresAt) })
	}))
	r.Post("/api/v1/admin/announcements/{announcement}/withdraw", endpoint(id, administrator, func(ctx context.Context, x call, in otpRequest) (any, error) {
		a, err := pathID(x, "announcement")
		if err != nil {
			return nil, err
		}
		return approved(x, in.OTP, func(p auth.Approval) (any, error) { return nil, s.Withdraw(ctx, x.actor, p, a) })
	}))

	r.Post("/api/v1/notifications/read-all", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) { return nil, n.ReadAll(ctx, x.actor.ID) }))
	r.Get("/api/v1/notifications", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return n.Inbox(ctx, x.actor.ID, x.cursor)
	}))
	r.Post("/api/v1/notifications/{notification}/read", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		nid, err := pathID(x, "notification")
		if err != nil {
			return nil, err
		}
		return nil, n.Read(ctx, x.actor.ID, nid)
	}))
	r.Get("/api/v1/admin/notification-templates", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return n.Templates(ctx, x.actor)
	}))
	r.Put("/api/v1/admin/notification-templates", endpoint(id, administrator, func(ctx context.Context, x call, in templateRequest) (any, error) {
		return approved(x, in.OTP, func(p auth.Approval) (any, error) {
			t, err := n.SaveTemplate(ctx, x.actor, p, in.Template)
			return created{t}, err
		})
	}))
	r.Get("/api/v1/admin/notifications", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return n.Deliveries(ctx, x.actor, x.http.URL.Query().Get("state"), x.cursor)
	}))
}
