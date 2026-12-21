package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/plan"
	"dtros.panel/backend/internal/subscription"
)

// CommerceAPI 挂载套餐目录、订阅和付费意图接口，复用身份层的认证、限流与错误映射。
type CommerceAPI struct {
	Identity      IdentityAPI
	Plans         *plan.Service
	Subscriptions *subscription.Service
}

type publishPlanRequest struct {
	plan.Publish
	OTP string `json:"otp"`
}

type planSettingsRequest struct {
	plan.Settings
	OTP string `json:"otp"`
}

type addGroupRequest struct {
	Name string `json:"name"`
	OTP  string `json:"otp"`
}

type trialRequest struct {
	VersionID auth.ID `json:"version_id"`
}

type subscriptionStateRequest struct {
	Action string `json:"action"`
}

type subscriptionKeyRequest struct {
	Rotate bool `json:"rotate"`
}

type dropDeviceRequest struct {
	DeviceID auth.ID `json:"device_id"`
}

type subscriptionKey struct {
	Key string `json:"key"`
}

type created struct {
	ID auth.ID `json:"id"`
}

// pathID 解析路径中的 UUID。格式错误按参数错误处理，避免泄露资源是否存在。
func pathID(x call, name string) (auth.ID, error) {
	var id auth.ID
	if err := id.Scan(chi.URLParam(x.http, name)); err != nil || !id.Valid {
		return id, auth.Invalid
	}
	return id, nil
}

func approval(x call, otp string) (auth.Approval, error) {
	if len(otp) == 0 {
		return auth.Approval{}, auth.Invalid
	}
	return auth.Approval{OTP: otp, Request: x.request}, nil
}

func (api CommerceAPI) Mount(r chi.Router) {
	id, plans, subs := api.Identity, api.Plans, api.Subscriptions
	r.Get("/api/v1/plans", endpoint(id, public, func(ctx context.Context, x call, b empty) (any, error) {
		return plans.Catalog(ctx, auth.Actor{}, x.cursor)
	}))
	r.Get("/api/v1/admin/plans", endpoint(id, administrator, func(ctx context.Context, x call, b empty) (any, error) {
		return plans.Catalog(ctx, x.actor, x.cursor)
	}))
	r.Post("/api/v1/admin/plans", endpoint(id, administrator, func(ctx context.Context, x call, b publishPlanRequest) (any, error) {
		p, err := approval(x, b.OTP)
		if err != nil {
			return nil, err
		}
		return plans.Publish(ctx, x.actor, p, b.Publish)
	}))
	r.Patch("/api/v1/admin/plans/{plan}", endpoint(id, administrator, func(ctx context.Context, x call, b planSettingsRequest) (any, error) {
		planID, err := pathID(x, "plan")
		if err != nil {
			return nil, err
		}
		p, err := approval(x, b.OTP)
		if err != nil {
			return nil, err
		}
		return nil, plans.Configure(ctx, x.actor, p, planID, b.Settings)
	}))
	r.Get("/api/v1/admin/plans/{plan}/versions", endpoint(id, administrator, func(ctx context.Context, x call, b empty) (any, error) {
		planID, err := pathID(x, "plan")
		if err != nil {
			return nil, err
		}
		return plans.History(ctx, x.actor, planID, x.cursor)
	}))
	r.Get("/api/v1/admin/node-groups", endpoint(id, administrator, func(ctx context.Context, x call, b empty) (any, error) {
		return plans.Groups(ctx, x.actor, x.cursor)
	}))
	r.Post("/api/v1/admin/node-groups", endpoint(id, administrator, func(ctx context.Context, x call, b addGroupRequest) (any, error) {
		p, err := approval(x, b.OTP)
		if err != nil {
			return nil, err
		}
		group, err := plans.AddGroup(ctx, x.actor, p, b.Name)
		return created{group}, err
	}))
	r.Post("/api/v1/subscriptions/trial", endpoint(id, user, func(ctx context.Context, x call, b trialRequest) (any, error) {
		sub, err := subs.Trial(ctx, x.actor.ID, b.VersionID)
		return created{sub}, err
	}))
	r.Get("/api/v1/subscriptions", endpoint(id, user, func(ctx context.Context, x call, b empty) (any, error) {
		return subs.List(ctx, x.actor.ID, auth.ID{}, x.cursor)
	}))
	r.Get("/api/v1/subscriptions/{subscription}", endpoint(id, user, func(ctx context.Context, x call, b empty) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		return subs.Detail(ctx, x.actor.ID, sub)
	}))
	r.Get("/api/v1/subscriptions/{subscription}/history", endpoint(id, user, func(ctx context.Context, x call, b empty) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		return subs.History(ctx, x.actor.ID, sub, x.cursor, x.http.URL.Query().Get("kind"))
	}))
	r.Post("/api/v1/subscriptions/{subscription}/state", endpoint(id, user, func(ctx context.Context, x call, b subscriptionStateRequest) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		return nil, subs.Change(ctx, x.actor.ID, sub, b.Action)
	}))
	r.Post("/api/v1/subscriptions/{subscription}/reset", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		if err = id.External.Auth.Limit(ctx, "traffic-reset", x.actor.ID.String(), 5); err != nil {
			return nil, err
		}
		return subs.ResetTraffic(ctx, x.actor.ID, sub)
	}))
	r.Post("/api/v1/subscriptions/{subscription}/key", endpoint(id, user, func(ctx context.Context, x call, b subscriptionKeyRequest) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		key, err := subs.Key(ctx, x.actor.ID, sub, b.Rotate)
		if err != nil || !b.Rotate {
			return nil, err
		}
		return subscriptionKey{key}, nil
	}))
	r.Patch("/api/v1/subscriptions/{subscription}/devices/{device}", endpoint(id, user, func(ctx context.Context, x call, b deviceNameRequest) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		device, err := pathID(x, "device")
		if err != nil {
			return nil, err
		}
		return nil, subs.RenameDevice(ctx, x.actor.ID, sub, device, b.Label)
	}))
	r.Post("/api/v1/subscriptions/{subscription}/devices/revoke", endpoint(id, user, func(ctx context.Context, x call, b dropDeviceRequest) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		return nil, subs.Drop(ctx, x.actor.ID, sub, b.DeviceID)
	}))
	r.Post("/api/v1/orders", endpoint(id, user, func(ctx context.Context, x call, b subscription.Checkout) (any, error) {
		return subs.Checkout(ctx, x.actor.ID, x.http.Header.Get("Idempotency-Key"), b)
	}))
	r.Get("/api/v1/subscriptions/{subscription}/imports", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		return subs.ImportLink(ctx, x.actor.ID, sub, x.http.Header.Get("X-Device-ID"))
	}))
	r.Get("/api/v1/subscription/import/{format}/{token}", api.profile)
	// 订阅拉取不使用登录令牌，只认订阅密钥和客户端声明的设备标识。
	r.Get("/api/v1/subscription/feed", endpoint(id, public, func(ctx context.Context, x call, b empty) (any, error) {
		h := x.http.Header
		return subs.Download(ctx, h.Get("X-Subscription-Key"), h.Get("X-Device-ID"), x.http.URL.Query().Get("format"))
	}))
}

func (api CommerceAPI) profile(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if _, err := api.Identity.prepare(ctx, r, public); err != nil {
		failure(w, err)
		return
	}
	profile, err := api.Subscriptions.Profile(ctx, chi.URLParam(r, "token"), chi.URLParam(r, "format"))
	if err != nil {
		failure(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Disposition", "attachment; filename="+profile.Filename)
	h.Set("Content-Type", profile.ContentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(profile.Body)
}
