package httpapi

import (
	"context"

	"github.com/go-chi/chi/v5"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/promotion"
	"dtros.panel/backend/internal/redeem"
)

// PromotionAPI 挂载优惠券、邀请、佣金与提现接口。
type PromotionAPI struct {
	Identity  IdentityAPI
	Promotion *promotion.Service
	// Redeem 为空时不挂载兑换码接口。
	Redeem *redeem.Service
}

type addCouponRequest struct {
	promotion.NewCoupon
	OTP string `json:"otp"`
}

type ratesRequest struct {
	FirstBps *int32 `json:"first_bps"`
	RenewBps *int32 `json:"renew_bps"`
	OTP      string `json:"otp"`
}

type amountRequest struct {
	Amount   int64  `json:"amount,string"`
	Currency string `json:"currency"`
}

type withdrawRequest struct {
	Amount      int64  `json:"amount,string"`
	Currency    string `json:"currency"`
	Destination string `json:"destination"`
}

type reviewRequest struct {
	Action string `json:"action"`
	Note   string `json:"note"`
	OTP    string `json:"otp"`
}

type settingsRequest struct {
	Withdrawal *bool  `json:"withdrawal"`
	OTP        string `json:"otp"`
}

func (api PromotionAPI) Mount(r chi.Router) {
	id, s := api.Identity, api.Promotion
	if api.Redeem != nil {
		mountRedeem(r, id, api.Redeem)
	}
	approved := func(x call, otp string, fn func(auth.Approval) (any, error)) (any, error) {
		p, err := approval(x, otp)
		if err != nil {
			return nil, err
		}
		return fn(p)
	}
	r.Get("/api/v1/admin/coupons", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Coupons(ctx, x.actor, x.cursor)
	}))
	r.Post("/api/v1/admin/coupons", endpoint(id, administrator, func(ctx context.Context, x call, in addCouponRequest) (any, error) {
		return approved(x, in.OTP, func(p auth.Approval) (any, error) {
			c, err := s.AddCoupon(ctx, x.actor, p, in.NewCoupon)
			return created{c}, err
		})
	}))
	r.Post("/api/v1/admin/coupons/{coupon}/disable", endpoint(id, administrator, func(ctx context.Context, x call, in otpRequest) (any, error) {
		coupon, err := pathID(x, "coupon")
		if err != nil {
			return nil, err
		}
		return approved(x, in.OTP, func(p auth.Approval) (any, error) { return nil, s.DisableCoupon(ctx, x.actor, p, coupon) })
	}))
	r.Patch("/api/v1/admin/invites/{invite}", endpoint(id, administrator, func(ctx context.Context, x call, in ratesRequest) (any, error) {
		invite, err := pathID(x, "invite")
		if err != nil || in.FirstBps == nil || in.RenewBps == nil {
			return nil, auth.Invalid
		}
		return approved(x, in.OTP, func(p auth.Approval) (any, error) {
			return nil, s.SetRates(ctx, x.actor, p, invite, *in.FirstBps, *in.RenewBps)
		})
	}))
	r.Get("/api/v1/admin/affiliate/settings", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Settings(ctx, x.actor)
	}))
	r.Put("/api/v1/admin/affiliate/settings", endpoint(id, administrator, func(ctx context.Context, x call, in settingsRequest) (any, error) {
		if in.Withdrawal == nil {
			return nil, auth.Invalid
		}
		return approved(x, in.OTP, func(p auth.Approval) (any, error) { return nil, s.SetWithdrawal(ctx, x.actor, p, *in.Withdrawal) })
	}))
	r.Get("/api/v1/admin/withdrawals", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.AdminWithdrawals(ctx, x.actor, x.http.URL.Query().Get("state"), x.cursor)
	}))
	r.Get("/api/v1/admin/withdrawals/{withdrawal}", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		w, err := pathID(x, "withdrawal")
		if err != nil {
			return nil, err
		}
		return s.Withdrawal(ctx, x.actor, w)
	}))
	r.Post("/api/v1/admin/withdrawals/{withdrawal}/review", endpoint(id, administrator, func(ctx context.Context, x call, in reviewRequest) (any, error) {
		w, err := pathID(x, "withdrawal")
		if err != nil {
			return nil, err
		}
		return approved(x, in.OTP, func(p auth.Approval) (any, error) { return nil, s.Review(ctx, x.actor, p, w, in.Action, in.Note) })
	}))
	r.Get("/api/v1/invites", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Invites(ctx, x.actor.ID)
	}))
	r.Post("/api/v1/invites", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.AddInvite(ctx, x.actor.ID)
	}))
	r.Get("/api/v1/affiliate", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Balances(ctx, x.actor.ID)
	}))
	r.Get("/api/v1/affiliate/commissions", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Commissions(ctx, x.actor.ID, x.cursor)
	}))
	r.Post("/api/v1/affiliate/transfers", endpoint(id, user, func(ctx context.Context, x call, in amountRequest) (any, error) {
		return nil, s.Transfer(ctx, x.actor.ID, x.http.Header.Get("Idempotency-Key"), in.Amount, in.Currency)
	}))
	r.Get("/api/v1/affiliate/withdrawals", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Withdrawals(ctx, x.actor.ID, x.cursor)
	}))
	r.Post("/api/v1/affiliate/withdrawals", endpoint(id, user, func(ctx context.Context, x call, in withdrawRequest) (any, error) {
		return s.Withdraw(ctx, x.actor.ID, x.http.Header.Get("Idempotency-Key"), in.Amount, in.Currency, in.Destination)
	}))
}
