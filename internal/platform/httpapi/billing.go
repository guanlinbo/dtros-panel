package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/billing"
)

// BillingAPI 挂载钱包、订单支付、渠道回调和财务管理接口。
type BillingAPI struct {
	Identity IdentityAPI
	Billing  *billing.Service
}

type depositRequest struct {
	Amount   int64  `json:"amount,string"`
	Currency string `json:"currency"`
}

type startPaymentRequest struct {
	ChannelID auth.ID `json:"channel_id"`
}

type subscriptionRef struct {
	SubscriptionID auth.ID `json:"subscription_id"`
}

type addChannelRequest struct {
	billing.NewChannel
	OTP string `json:"otp"`
}

type channelStateRequest struct {
	Enabled *bool  `json:"enabled"`
	OTP     string `json:"otp"`
}

type refundRequest struct {
	Revoke *bool  `json:"revoke"`
	OTP    string `json:"otp"`
}

type otpRequest struct {
	OTP string `json:"otp"`
}

// 回调报文上限。签名覆盖原始字节，因此不经过通用 JSON 解码。
const callbackLimit = 65536

func (api BillingAPI) callback(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	x, err := api.Identity.prepare(ctx, r, public)
	if err != nil {
		failure(w, err)
		return
	}
	channel, err := pathID(x, "channel")
	if err != nil {
		failure(w, err)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, callbackLimit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if !errors.As(err, &tooLarge) {
			err = auth.Invalid
		}
		failure(w, err)
		return
	}
	if err = api.Billing.Callback(ctx, channel, r.Header.Get("X-DTROS-Timestamp"), r.Header.Get("X-DTROS-Signature"), body); err != nil {
		failure(w, err)
		return
	}
	reply(w, 200, "ok")
}

type renewalResult struct {
	Last *billing.Renewal `json:"last"`
}

func (api BillingAPI) Mount(r chi.Router) {
	id, b := api.Identity, api.Billing
	r.Post("/api/v1/payments/callback/{channel}", api.callback)
	r.Get("/api/v1/payment-channels", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return b.OpenChannels(ctx)
	}))
	r.Get("/api/v1/wallet", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return b.Wallet(ctx, x.actor.ID)
	}))
	// 最近一次自动续费尝试，没有记录时 last 为 null。
	r.Get("/api/v1/subscriptions/{subscription}/renewal", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		last, err := b.LastRenewal(ctx, x.actor.ID, sub)
		return renewalResult{last}, err
	}))
	r.Get("/api/v1/wallet/entries", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return b.Entries(ctx, x.actor.ID, x.cursor)
	}))
	r.Post("/api/v1/wallet/deposits", endpoint(id, user, func(ctx context.Context, x call, in depositRequest) (any, error) {
		return b.Deposit(ctx, x.actor.ID, x.http.Header.Get("Idempotency-Key"), in.Amount, in.Currency)
	}))
	r.Get("/api/v1/orders", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		return b.Orders(ctx, x.actor.ID, auth.ID{}, x.cursor)
	}))
	r.Get("/api/v1/orders/{order}", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		order, err := pathID(x, "order")
		if err != nil {
			return nil, err
		}
		return b.Order(ctx, x.actor.ID, order)
	}))
	r.Post("/api/v1/orders/{order}/pay-balance", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		order, err := pathID(x, "order")
		if err != nil {
			return nil, err
		}
		sub, err := b.PayBalance(ctx, x.actor.ID, order)
		return subscriptionRef{sub}, err
	}))
	r.Post("/api/v1/orders/{order}/payments", endpoint(id, user, func(ctx context.Context, x call, in startPaymentRequest) (any, error) {
		order, err := pathID(x, "order")
		if err != nil {
			return nil, err
		}
		return b.Start(ctx, x.actor.ID, order, in.ChannelID)
	}))
	r.Post("/api/v1/orders/{order}/cancel", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		order, err := pathID(x, "order")
		if err != nil {
			return nil, err
		}
		return nil, b.Cancel(ctx, x.actor.ID, order)
	}))
	r.Get("/api/v1/admin/payment-channels", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return b.Channels(ctx, x.actor)
	}))
	r.Post("/api/v1/admin/payment-channels", endpoint(id, administrator, func(ctx context.Context, x call, in addChannelRequest) (any, error) {
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		channel, err := b.AddChannel(ctx, x.actor, p, in.NewChannel)
		return created{channel}, err
	}))
	r.Patch("/api/v1/admin/payment-channels/{channel}", endpoint(id, administrator, func(ctx context.Context, x call, in channelStateRequest) (any, error) {
		channel, err := pathID(x, "channel")
		if err != nil || in.Enabled == nil {
			return nil, auth.Invalid
		}
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		return nil, b.EnableChannel(ctx, x.actor, p, channel, *in.Enabled)
	}))
	r.Post("/api/v1/admin/orders/{order}/refund", endpoint(id, administrator, func(ctx context.Context, x call, in refundRequest) (any, error) {
		order, err := pathID(x, "order")
		if err != nil || in.Revoke == nil {
			return nil, auth.Invalid
		}
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		return nil, b.Refund(ctx, x.actor, p, order, *in.Revoke)
	}))
	r.Get("/api/v1/admin/reconciliations", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		if x.status != "" && x.status != "open" {
			return nil, auth.Invalid
		}
		return b.Reconciliations(ctx, x.actor, x.status == "open", x.cursor)
	}))
	r.Post("/api/v1/admin/reconciliations/{reconciliation}/resolve", endpoint(id, administrator, func(ctx context.Context, x call, in otpRequest) (any, error) {
		rec, err := pathID(x, "reconciliation")
		if err != nil {
			return nil, err
		}
		p, err := approval(x, in.OTP)
		if err != nil {
			return nil, err
		}
		return nil, b.Resolve(ctx, x.actor, p, rec)
	}))
	api.mountAdminTools(r)
}
