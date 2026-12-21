package httpapi

import (
	"context"

	"github.com/go-chi/chi/v5"

	"dtros.panel/backend/internal/auth"
)

// 管理端用户与资金工具，见决策 0016。写操作都需要动态码；资金操作另需 Idempotency-Key。

type createUserRequest struct {
	auth.NewUser
	OTP string `json:"otp"`
}

type editUserRequest struct {
	auth.UserEdit
	OTP string `json:"otp"`
}

type adjustRequest struct {
	Amount   int64  `json:"amount,string"`
	Currency string `json:"currency"`
	Reason   string `json:"reason"`
	OTP      string `json:"otp"`
}

type completeRequest struct {
	Reason string `json:"reason"`
	OTP    string `json:"otp"`
}

type completed struct {
	SubscriptionID auth.ID `json:"subscription_id"`
}

func (api BillingAPI) mountAdminTools(r chi.Router) {
	id, b := api.Identity, api.Billing
	s := id.External.Auth
	r.Post("/api/v1/admin/users", endpoint(id, administrator, func(ctx context.Context, x call, in createUserRequest) (any, error) {
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		user, err := s.CreateUser(ctx, x.actor, p, in.NewUser)
		return created{user}, err
	}))
	r.Patch("/api/v1/admin/users/{user}", endpoint(id, administrator, func(ctx context.Context, x call, in editUserRequest) (any, error) {
		user, err := pathID(x, "user")
		if err != nil {
			return nil, err
		}
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		return nil, s.EditUser(ctx, x.actor, p, user, in.UserEdit)
	}))
	r.Post("/api/v1/admin/users/{user}/balance", endpoint(id, administrator, func(ctx context.Context, x call, in adjustRequest) (any, error) {
		user, err := pathID(x, "user")
		if err != nil {
			return nil, err
		}
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		return b.Adjust(ctx, x.actor, p, user, x.http.Header.Get("Idempotency-Key"), in.Amount, in.Currency, in.Reason)
	}))
	r.Post("/api/v1/admin/orders/{order}/complete", endpoint(id, administrator, func(ctx context.Context, x call, in completeRequest) (any, error) {
		order, err := pathID(x, "order")
		if err != nil {
			return nil, err
		}
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		target, err := b.Complete(ctx, x.actor, p, order, x.http.Header.Get("Idempotency-Key"), in.Reason)
		return completed{target}, err
	}))
}
