package httpapi

import (
	"context"

	"github.com/go-chi/chi/v5"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/redeem"
)

type redeemBatchRequest struct {
	redeem.NewBatch
	OTP string `json:"otp"`
}

type redeemRequest struct {
	Code           string  `json:"code"`
	SubscriptionID auth.ID `json:"subscription_id"`
}

// mountRedeem 挂载兑换码接口。用户兑换每分钟最多 5 次，失败与成功都计数，防止枚举。
func mountRedeem(r chi.Router, id IdentityAPI, s *redeem.Service) {
	r.Get("/api/v1/admin/redeem-batches", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Batches(ctx, x.actor, x.cursor)
	}))
	r.Post("/api/v1/admin/redeem-batches", endpoint(id, administrator, func(ctx context.Context, x call, in redeemBatchRequest) (any, error) {
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		return s.Generate(ctx, x.actor, p, in.NewBatch)
	}))
	r.Get("/api/v1/admin/redeem-batches/{batch}/codes", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		batch, err := pathID(x, "batch")
		if err != nil {
			return nil, err
		}
		return s.Codes(ctx, x.actor, batch)
	}))
	r.Post("/api/v1/admin/redeem-batches/{batch}/disable", endpoint(id, administrator, func(ctx context.Context, x call, in otpRequest) (any, error) {
		batch, err := pathID(x, "batch")
		if err != nil {
			return nil, err
		}
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		return nil, s.Disable(ctx, x.actor, p, batch)
	}))
	r.Post("/api/v1/redeem", endpoint(id, user, func(ctx context.Context, x call, in redeemRequest) (any, error) {
		if err := id.External.Auth.Limit(ctx, "redeem", x.actor.ID.String(), 5); err != nil {
			return nil, err
		}
		return s.Redeem(ctx, x.actor.ID, in.Code, in.SubscriptionID)
	}))
}
