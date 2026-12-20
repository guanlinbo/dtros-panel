package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/nodes"
	"dtros.panel/backend/internal/subscription"
)

// NodeAPI 挂载节点与路由管理、节点协议和订阅用量接口。
type NodeAPI struct {
	Identity      IdentityAPI
	Nodes         *nodes.Service
	Subscriptions *subscription.Service
}

type addNodeRequest struct {
	nodes.NewNode
	OTP string `json:"otp"`
}

type nodeModeRequest struct {
	Maintenance   *bool  `json:"maintenance"`
	MultiplierBps *int64 `json:"multiplier_bps"`
	OTP           string `json:"otp"`
}

type memberRequest struct {
	NodeID auth.ID `json:"node_id"`
	Action string  `json:"action"`
	OTP    string  `json:"otp"`
}

type addPolicyRequest struct {
	nodes.NewPolicy
	OTP string `json:"otp"`
}

type draftRequest struct {
	nodes.Draft
	OTP string `json:"otp"`
}

type heartbeatRequest struct {
	LoadBps     int32 `json:"load_bps"`
	Connections int64 `json:"connections"`
}

type trafficRequest struct {
	Reports []nodes.Report `json:"reports"`
}

// 节点轮询频率高于用户请求，按节点单独限流。
const nodeRequestsPerMinute = 300

func nodeEndpoint[T any](api NodeAPI, apply func(context.Context, db.Node, call, T) (any, error)) http.HandlerFunc {
	return endpoint(api.Identity, public, func(ctx context.Context, x call, body T) (any, error) {
		n, err := api.Nodes.Authenticate(ctx, x.http.Header.Get("Authorization"))
		if err != nil {
			return nil, err
		}
		if err = api.Identity.External.Auth.Limit(ctx, "node", n.ID.String(), nodeRequestsPerMinute); err != nil {
			return nil, err
		}
		return apply(ctx, n, x, body)
	})
}

func (api NodeAPI) Mount(r chi.Router) {
	id, s := api.Identity, api.Nodes
	withOTP := func(x call, otp string, fn func(auth.Approval) (any, error)) (any, error) {
		p, err := approval(x, otp)
		if err != nil {
			return nil, err
		}
		return fn(p)
	}
	r.Get("/api/v1/admin/nodes", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Nodes(ctx, x.actor, x.cursor)
	}))
	r.Post("/api/v1/admin/nodes", endpoint(id, administrator, func(ctx context.Context, x call, in addNodeRequest) (any, error) {
		return withOTP(x, in.OTP, func(p auth.Approval) (any, error) { return s.AddNode(ctx, x.actor, p, in.NewNode) })
	}))
	r.Patch("/api/v1/admin/nodes/{node}", endpoint(id, administrator, func(ctx context.Context, x call, in nodeModeRequest) (any, error) {
		node, err := pathID(x, "node")
		if err != nil || in.Maintenance == nil || in.MultiplierBps == nil {
			return nil, auth.Invalid
		}
		return withOTP(x, in.OTP, func(p auth.Approval) (any, error) {
			return nil, s.Configure(ctx, x.actor, p, node, *in.Maintenance, *in.MultiplierBps)
		})
	}))
	r.Post("/api/v1/admin/nodes/{node}/credential", endpoint(id, administrator, func(ctx context.Context, x call, in otpRequest) (any, error) {
		node, err := pathID(x, "node")
		if err != nil {
			return nil, err
		}
		return withOTP(x, in.OTP, func(p auth.Approval) (any, error) { return s.Rotate(ctx, x.actor, p, node) })
	}))
	r.Post("/api/v1/admin/node-groups/{group}/members", endpoint(id, administrator, func(ctx context.Context, x call, in memberRequest) (any, error) {
		group, err := pathID(x, "group")
		if err != nil || !in.NodeID.Valid || (in.Action != "add" && in.Action != "remove") {
			return nil, auth.Invalid
		}
		return withOTP(x, in.OTP, func(p auth.Approval) (any, error) {
			return nil, s.Member(ctx, x.actor, p, group, in.NodeID, in.Action == "add")
		})
	}))
	r.Get("/api/v1/admin/routing/policies", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Policies(ctx, x.actor, x.cursor)
	}))
	r.Post("/api/v1/admin/routing/policies", endpoint(id, administrator, func(ctx context.Context, x call, in addPolicyRequest) (any, error) {
		return withOTP(x, in.OTP, func(p auth.Approval) (any, error) {
			policy, err := s.AddPolicy(ctx, x.actor, p, in.NewPolicy)
			return created{policy}, err
		})
	}))
	r.Get("/api/v1/admin/routing/policies/{policy}/versions", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		policy, err := pathID(x, "policy")
		if err != nil {
			return nil, err
		}
		return s.Versions(ctx, x.actor, policy, x.cursor)
	}))
	r.Post("/api/v1/admin/routing/policies/{policy}/versions", endpoint(id, administrator, func(ctx context.Context, x call, in draftRequest) (any, error) {
		policy, err := pathID(x, "policy")
		if err != nil {
			return nil, err
		}
		return withOTP(x, in.OTP, func(p auth.Approval) (any, error) { return s.AddDraft(ctx, x.actor, p, policy, in.Draft) })
	}))
	r.Post("/api/v1/admin/routing/versions/{version}/publish", endpoint(id, administrator, func(ctx context.Context, x call, in otpRequest) (any, error) {
		version, err := pathID(x, "version")
		if err != nil {
			return nil, err
		}
		return withOTP(x, in.OTP, func(p auth.Approval) (any, error) { return s.Publish(ctx, x.actor, p, version) })
	}))
	r.Get("/api/v1/admin/routing/versions/{version}/receipts", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		version, err := pathID(x, "version")
		if err != nil {
			return nil, err
		}
		return s.Receipts(ctx, x.actor, version)
	}))
	r.Get("/api/v1/subscriptions/{subscription}/usage", endpoint(id, user, func(ctx context.Context, x call, _ empty) (any, error) {
		sub, err := pathID(x, "subscription")
		if err != nil {
			return nil, err
		}
		var before pgtype.Timestamptz
		if raw := x.http.URL.Query().Get("before"); raw != "" {
			t, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return nil, auth.Invalid
			}
			before = pgtype.Timestamptz{Time: t, Valid: true}
		}
		return api.Subscriptions.Usage(ctx, x.actor.ID, sub, before)
	}))
	r.Post("/api/v1/node/heartbeat", nodeEndpoint(api, func(ctx context.Context, n db.Node, _ call, in heartbeatRequest) (any, error) {
		return nil, s.Heartbeat(ctx, n, in.LoadBps, in.Connections)
	}))
	r.Get("/api/v1/node/users", nodeEndpoint(api, func(ctx context.Context, n db.Node, _ call, _ empty) (any, error) {
		return s.Users(ctx, n)
	}))
	r.Get("/api/v1/node/routing", nodeEndpoint(api, func(ctx context.Context, n db.Node, _ call, _ empty) (any, error) {
		return s.Routing(ctx, n)
	}))
	r.Post("/api/v1/node/routing/receipts", nodeEndpoint(api, func(ctx context.Context, n db.Node, _ call, in nodes.NewReceipt) (any, error) {
		return nil, s.Receipt(ctx, n, in)
	}))
	r.Post("/api/v1/node/traffic", nodeEndpoint(api, func(ctx context.Context, n db.Node, _ call, in trafficRequest) (any, error) {
		return s.Traffic(ctx, n, in.Reports)
	}))
}
