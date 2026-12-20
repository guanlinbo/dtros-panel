package billing

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/ledger"
	"dtros.panel/backend/internal/subscription"
)

func textOf(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func (s *Service) Channels(ctx context.Context, a auth.Actor) ([]db.PaymentChannel, error) {
	if err := s.admin.CheckBilling(ctx, a); err != nil {
		return nil, err
	}
	return s.q.Channels(ctx)
}

type NewChannel struct {
	Name      string `json:"name"`
	SecretRef string `json:"secret_ref"`
	FeeBps    int32  `json:"fee_bps"`
}

// AddChannel 新建停用状态的 Mock 渠道。密钥引用必须已由配置注入，渠道表不保存密钥本身。
func (s *Service) AddChannel(ctx context.Context, a auth.Actor, proof auth.Approval, c NewChannel) (ID, error) {
	var id ID
	name := strings.TrimSpace(c.Name)
	if name == "" || len(name) > 64 || name != c.Name || c.FeeBps < 0 || c.FeeBps > 10000 || s.secrets[c.SecretRef] == nil {
		return id, auth.Invalid
	}
	err := s.admin.ManageBilling(ctx, a, proof, "channel.create", func(q *db.Queries) (string, error) {
		var err error
		id, err = q.AddChannel(ctx, db.AddChannelParams{Name: name, SecretRef: c.SecretRef, FeeBps: c.FeeBps})
		return id.String(), err
	})
	return id, err
}

func (s *Service) EnableChannel(ctx context.Context, a auth.Actor, proof auth.Approval, id ID, enabled bool) error {
	action := "channel.disable"
	if enabled {
		action = "channel.enable"
	}
	return s.admin.ManageBilling(ctx, a, proof, action, func(q *db.Queries) (string, error) {
		n, err := q.EnableChannel(ctx, db.EnableChannelParams{ID: id, Enabled: enabled})
		if err == nil && n == 0 {
			err = auth.NotFound
		}
		return id.String(), err
	})
}

// Refund 把已完成套餐订单全额退回用户钱包，并按要求撤销该订单履约的订阅。
func (s *Service) Refund(ctx context.Context, a auth.Actor, proof auth.Approval, order ID, revoke bool) error {
	return s.admin.ManageBilling(ctx, a, proof, "order.refund", func(q *db.Queries) (string, error) {
		o, err := q.AdminOrder(ctx, order)
		if err != nil {
			return "", missing(err)
		}
		if o.State != "completed" || o.Kind == "deposit" {
			return "", auth.Conflict
		}
		original, err := q.PostingByKey(ctx, "order:"+o.ID.String())
		if err != nil {
			return "", missing(err)
		}
		_, err = ledger.Post(ctx, q, ledger.Posting{Key: "refund:" + o.ID.String(), Currency: o.Currency, Reason: "refund", Order: o.ID, Reversal: original,
			Lines: []ledger.Line{{Kind: "revenue", Amount: -o.Amount}, {User: o.UserID, Kind: "available", Amount: o.Amount}}})
		if err != nil {
			return "", err
		}
		if err = transition(ctx, q, o.ID, "refunded", "admin"); err != nil {
			return "", err
		}
		if s.rewards != nil {
			if err = s.rewards.Reverse(ctx, q, o.ID); err != nil {
				return "", err
			}
		}
		if revoke {
			target, err := q.Fulfilled(ctx, o.ID)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return "", err
			}
			if target.Valid {
				if err = subscription.Revoke(ctx, q, o.UserID, target, "refund"); err != nil {
					return "", err
				}
			}
		}
		return o.ID.String(), nil
	})
}

func (s *Service) Reconciliations(ctx context.Context, a auth.Actor, open bool, cursor ID) ([]db.ReconciliationsRow, error) {
	if err := s.admin.CheckBilling(ctx, a); err != nil {
		return nil, err
	}
	return s.q.Reconciliations(ctx, db.ReconciliationsParams{OpenOnly: open, CursorID: cursor})
}

func (s *Service) Resolve(ctx context.Context, a auth.Actor, proof auth.Approval, id ID) error {
	return s.admin.ManageBilling(ctx, a, proof, "reconciliation.resolve", func(q *db.Queries) (string, error) {
		n, err := q.ResolveReconciliation(ctx, id)
		if err == nil && n == 0 {
			err = auth.Conflict
		}
		return id.String(), err
	})
}
