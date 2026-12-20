package httpapi

import (
	"context"

	"github.com/go-chi/chi/v5"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/portal"
)

type PortalAPI struct {
	Identity IdentityAPI
	Portal   *portal.Service
}
type siteInput struct {
	portal.Content
	Revision *int64 `json:"revision"`
	OTP      string `json:"otp"`
}

func (a PortalAPI) Mount(r chi.Router) {
	i, s := a.Identity, a.Portal
	r.Get("/api/v1/site", endpoint(i, public, func(ctx context.Context, _ call, _ empty) (any, error) { return s.Read(ctx) }))
	r.Put("/api/v1/admin/site", endpoint(i, administrator, func(ctx context.Context, x call, b siteInput) (any, error) {
		if b.Revision == nil || b.OTP == "" {
			return nil, auth.Invalid
		}
		return nil, s.Save(ctx, x.actor, auth.Approval{OTP: b.OTP, Request: x.request}, *b.Revision, b.Content)
	}))
	r.Get("/api/v1/admin/me", endpoint(i, administrator, func(ctx context.Context, x call, _ empty) (any, error) { return s.Me(ctx, x.actor) }))
	r.Get("/api/v1/admin/admins", endpoint(i, administrator, func(ctx context.Context, x call, _ empty) (any, error) { return s.Staff(ctx, x.actor, x.cursor) }))
	r.Get("/api/v1/admin/orders", endpoint(i, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Orders(ctx, x.actor, x.cursor, x.http.URL.Query().Get("state"))
	}))
	r.Get("/api/v1/admin/subscriptions", endpoint(i, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Subscriptions(ctx, x.actor, x.cursor, x.http.URL.Query().Get("state"))
	}))
	r.Get("/api/v1/orders/{order}/summary", endpoint(i, user, func(ctx context.Context, x call, _ empty) (any, error) {
		id, err := pathID(x, "order")
		if err != nil {
			return nil, err
		}
		return s.Summary(ctx, x.actor.ID, id)
	}))
	r.Get("/api/v1/subscriptions/{subscription}/nodes", endpoint(i, user, func(ctx context.Context, x call, _ empty) (any, error) {
		id, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		return s.Nodes(ctx, x.actor.ID, id)
	}))
}
