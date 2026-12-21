package subscription

import (
	"context"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/ledger"
)

// Grant 在调用方事务内把兑换权益加到用户本人订阅：days 延长到期时间，traffic 给当期叠加流量。
// 只作用于已开始、未到期的有效订阅；plan 有效时订阅所属套餐必须一致。不满足时返回 Conflict。
func Grant(ctx context.Context, q *db.Queries, user, id ID, kind string, amount int64, plan ID) error {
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
	if (plan.Valid && v.PlanID != plan) || row.State != "active" || elapsed(row, now.Time) || row.StartsAt.Time.After(now.Time) {
		return auth.Conflict
	}
	switch kind {
	case "days":
		// 无期限订阅没有到期时间可延长。
		if !row.ExpiresAt.Valid {
			return auth.Conflict
		}
		if err = q.ExtendSubscription(ctx, db.ExtendSubscriptionParams{ID: row.ID, Days: int32(amount)}); err != nil {
			return err
		}
	case "traffic":
		if err = bonus(ctx, q, row, v, now.Time, amount); err != nil {
			return err
		}
	default:
		return auth.Invalid
	}
	return record(ctx, q, row, "redeem:"+kind)
}

// ResetResult 是一次手动重置的结果，Charged 为从钱包扣除的金额。
type ResetResult struct {
	PeriodID ID     `json:"period_id"`
	Charged  int64  `json:"charged,string"`
	Currency string `json:"currency"`
}

// ResetTraffic 让用户手动重置本人订阅的当期流量：在当前时刻结束旧周期，按原周期的结束时间开一个新周期。
// 套餐版本的 reset_price 为空时不允许；大于 0 时在同一事务内从钱包扣款并确认收入。
// 新周期保留未用完的叠加流量（按先消耗基础额度计算），已用为 0。当期尚未使用流量时返回 Conflict，避免重复扣款。
func (s *Service) ResetTraffic(ctx context.Context, user, id ID) (ResetResult, error) {
	var out ResetResult
	err := s.tx(ctx, func(q *db.Queries) error {
		if err := activeUser(ctx, q, user); err != nil {
			return err
		}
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
		if !v.ResetPrice.Valid || row.State != "active" || elapsed(row, now.Time) || row.StartsAt.Time.After(now.Time) {
			return auth.Conflict
		}
		p, err := period(ctx, q, row, v, now.Time)
		if err != nil {
			return err
		}
		if p.UsedBytes == 0 || !p.StartsAt.Time.Before(now.Time) {
			return auth.Conflict
		}
		if err = q.EndPeriod(ctx, db.EndPeriodParams{ID: p.ID, EndsAt: at(now.Time)}); err != nil {
			return err
		}
		left := min(p.BonusBytes, remaining(p.QuotaBytes, p.BonusBytes, p.UsedBytes))
		next, err := q.ResetPeriod(ctx, db.ResetPeriodParams{SubscriptionID: row.ID, StartsAt: at(now.Time), EndsAt: p.EndsAt, QuotaBytes: p.QuotaBytes, BonusBytes: left})
		if err != nil {
			return err
		}
		if price := v.ResetPrice.Int64; price > 0 {
			if _, err = ledger.Post(ctx, q, ledger.Posting{Key: "reset:" + p.ID.String(), Currency: v.Currency, Reason: "traffic_reset",
				Lines: []ledger.Line{{User: user, Kind: "available", Amount: -price}, {Kind: "revenue", Amount: price}}}); err != nil {
				return err
			}
		}
		out = ResetResult{next.ID, v.ResetPrice.Int64, v.Currency}
		return record(ctx, q, row, "reset")
	})
	return out, err
}
