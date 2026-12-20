package subscription

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/platform/keys"
)

type ID = auth.ID
type Service struct {
	pool       *pgxpool.Pool
	q          *db.Queries
	credential func(ID) string
	imports    *keys.Ring
}

func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, q: db.New(pool)} }

// WithCredential 注入由订阅密钥 ID 派生代理凭证的函数，订阅导出与节点用户列表使用同一派生。
func (s *Service) WithCredential(f func(ID) string) *Service {
	c := *s
	c.credential = f
	return &c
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
func lock(ctx context.Context, q *db.Queries, user, id ID) (sub, error) {
	row, err := q.LockOwned(ctx, db.LockOwnedParams{UserID: user, ID: id})
	return row, missing(err)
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
func record(ctx context.Context, q *db.Queries, row sub, reason string) error {
	return q.RecordSubscription(ctx, db.RecordSubscriptionParams{SubscriptionID: row.ID, VersionID: row.VersionID, State: row.State, Reason: reason})
}
func save(ctx context.Context, q *db.Queries, row sub, reason string) error {
	if err := q.SaveSubscription(ctx, db.SaveSubscriptionParams{ID: row.ID, VersionID: row.VersionID, StartsAt: row.StartsAt, ExpiresAt: row.ExpiresAt, State: row.State, AutoRenew: row.AutoRenew}); err != nil {
		return err
	}
	return record(ctx, q, row, reason)
}
func available(ctx context.Context, q *db.Queries, v terms) (db.Plan, error) {
	p, err := q.LockPlan(ctx, v.PlanID)
	if err != nil {
		return p, missing(err)
	}
	if !p.Public || p.Stock.Valid && p.Stock.Int64 == 0 {
		return p, auth.Conflict
	}
	rev, err := q.CurrentRevision(ctx, p.ID)
	if err != nil {
		return p, err
	}
	if v.Revision != rev {
		return p, auth.Conflict
	}
	return p, nil
}
func consume(ctx context.Context, q *db.Queries, v terms) error {
	n, err := q.ConsumeStock(ctx, v.PlanID)
	if err == nil && n != 1 {
		return auth.Conflict
	}
	return err
}
func create(ctx context.Context, q *db.Queries, user ID, v terms, now time.Time, why string) (ID, error) {
	row, err := q.AddSubscription(ctx, db.AddSubscriptionParams{UserID: user, VersionID: v.ID, StartsAt: at(now), ExpiresAt: deadline(now, now, v)})
	if err != nil {
		return ID{}, err
	}
	if _, err = period(ctx, q, row, v, now); err != nil {
		return ID{}, err
	}
	return row.ID, record(ctx, q, row, why)
}
func (s *Service) Trial(ctx context.Context, user, version ID) (ID, error) {
	var id ID
	if !version.Valid {
		return id, auth.Invalid
	}
	err := s.tx(ctx, func(q *db.Queries) error {
		if err := activeUser(ctx, q, user); err != nil {
			return err
		}
		v, err := q.PlanTerms(ctx, version)
		if err != nil {
			return missing(err)
		}
		if v.Period != "trial" || v.Price != 0 {
			return auth.Invalid
		}
		id, err = q.TrialID(ctx, db.TrialIDParams{UserID: user, PlanID: v.PlanID})
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err = available(ctx, q, v); err != nil {
			return err
		}
		if err = consume(ctx, q, v); err != nil {
			return err
		}
		now, err := q.DBTime(ctx)
		if err != nil {
			return err
		}
		id, err = create(ctx, q, user, v, now.Time, "trial")
		if err != nil {
			return err
		}
		return q.ClaimTrial(ctx, db.ClaimTrialParams{UserID: user, PlanID: v.PlanID, SubscriptionID: id})
	})
	return id, err
}

func transition(row *sub, v terms, action string, now time.Time) error {
	if action == "revoke" && row.State != "revoked" {
		row.State = "revoked"
		row.AutoRenew = false
		return nil
	}
	if elapsed(*row, now) || row.StartsAt.Time.After(now) {
		return auth.Conflict
	}
	switch action {
	case "pause":
		if row.State != "active" {
			return auth.Conflict
		}
		row.State = "paused"
	case "resume":
		if row.State != "paused" {
			return auth.Conflict
		}
		row.State = "active"
	case "auto_on", "auto_off":
		if row.State != "active" || !v.Renewable {
			return auth.Conflict
		}
		row.AutoRenew = action == "auto_on"
	case "revoke":
		return auth.Conflict
	default:
		return auth.Invalid
	}
	return nil
}
func (s *Service) Change(ctx context.Context, user, id ID, action string) error {
	return s.tx(ctx, func(q *db.Queries) error {
		row, err := lock(ctx, q, user, id)
		if err != nil {
			return err
		}
		v, err := q.PlanTerms(ctx, row.VersionID)
		if err != nil {
			return err
		}
		now, err := q.DBTime(ctx)
		if err != nil {
			return err
		}
		if err = transition(&row, v, action, now.Time); err != nil {
			return err
		}
		if action == "revoke" {
			if err = q.EndKeys(ctx, id); err != nil {
				return err
			}
		}
		return save(ctx, q, row, action)
	})
}

type View struct {
	db.SubscriptionsRow
	Quota     int64 `json:"quota_bytes,string"`
	Bonus     int64 `json:"bonus_bytes,string"`
	Used      int64 `json:"used_bytes,string"`
	Remaining int64 `json:"remaining_bytes,string"`
	Rate      int64 `json:"rate_bps,string"`
}

func (s *Service) List(ctx context.Context, user, target, cursor ID) ([]View, error) {
	rows, err := s.q.Subscriptions(ctx, db.SubscriptionsParams{UserID: user, Target: target, CursorID: cursor})
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for _, r := range rows {
		if (r.State == "active" || r.State == "paused") && r.ExpiresAt.Valid && !r.ObservedAt.Time.Before(r.ExpiresAt.Time) {
			r.State = "expired"
			r.AutoRenew = false
		}
		out = append(out, View{r, r.QuotaBytes, r.BonusBytes, r.UsedBytes, remaining(r.QuotaBytes, r.BonusBytes, r.UsedBytes), r.RateBps})
	}
	return out, nil
}
func (s *Service) Detail(ctx context.Context, user, id ID) (View, error) {
	rows, err := s.List(ctx, user, id, ID{})
	if err != nil {
		return View{}, err
	}
	if !id.Valid || len(rows) != 1 {
		return View{}, auth.NotFound
	}
	return rows[0], nil
}
func (s *Service) History(ctx context.Context, user, id, cursor ID, kind string) (any, error) {
	if _, err := s.q.Owned(ctx, db.OwnedParams{UserID: user, ID: id}); err != nil {
		return nil, missing(err)
	}
	switch kind {
	case "events":
		return s.q.SubEvents(ctx, db.SubEventsParams{SubscriptionID: id, CursorID: cursor})
	case "devices":
		return s.q.SubDevices(ctx, db.SubDevicesParams{SubscriptionID: id, CursorID: cursor})
	case "access":
		return s.q.AccessHistory(ctx, db.AccessHistoryParams{SubscriptionID: id, CursorID: cursor})
	default:
		return nil, auth.Invalid
	}
}

// Reserve 在开始支付时重新校验目录并预留有限库存，返回是否实际扣减。续费不占库存。
func Reserve(ctx context.Context, q *db.Queries, o db.Order) (bool, error) {
	if o.Kind == "renew" || o.Kind == "deposit" {
		return false, nil
	}
	v, err := q.PlanTerms(ctx, o.VersionID)
	if err != nil {
		return false, missing(err)
	}
	p, err := available(ctx, q, v)
	if err != nil || !p.Stock.Valid {
		return false, err
	}
	return true, q.TakeStock(ctx, p.ID)
}

// Release 回补 Reserve 扣减的库存。调用方须持有订单行锁。
func Release(ctx context.Context, q *db.Queries, o db.Order) error {
	if !o.Reserved {
		return nil
	}
	v, err := q.PlanTerms(ctx, o.VersionID)
	if err != nil {
		return err
	}
	if err = q.ReturnStock(ctx, v.PlanID); err != nil {
		return err
	}
	return q.SetReserved(ctx, db.SetReservedParams{ID: o.ID, Reserved: false})
}

// Revoke 撤销订阅并作废密钥，供退款等管理流程在同一事务内调用。已撤销时不重复记录。
func Revoke(ctx context.Context, q *db.Queries, user, id ID, reason string) error {
	row, err := lock(ctx, q, user, id)
	if err != nil || row.State == "revoked" {
		return err
	}
	if err = q.EndKeys(ctx, id); err != nil {
		return err
	}
	row.State, row.AutoRenew = "revoked", false
	return save(ctx, q, row, reason)
}

// Usage 返回本人订阅的小时用量汇总，按时间倒序，每页最多 200 条。
func (s *Service) Usage(ctx context.Context, user, id ID, before stamp) ([]db.UsageRollupsRow, error) {
	if _, err := s.q.Owned(ctx, db.OwnedParams{UserID: user, ID: id}); err != nil {
		return nil, missing(err)
	}
	return s.q.UsageRollups(ctx, db.UsageRollupsParams{SubscriptionID: id, Before: before})
}
