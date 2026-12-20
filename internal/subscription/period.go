package subscription

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

type stamp = pgtype.Timestamptz
type terms = db.PlanTermsRow
type sub = db.Subscription

func at(t time.Time) stamp              { return stamp{Time: t.UTC(), Valid: true} }
func elapsed(s sub, now time.Time) bool { return s.ExpiresAt.Valid && !now.Before(s.ExpiresAt.Time) }

// 按起始日锚定，短月取末日，下一次仍从原始日期计算。
func month(anchor time.Time, offset int) time.Time {
	a := anchor.UTC()
	last := time.Date(a.Year(), a.Month()+time.Month(offset)+1, 0, a.Hour(), a.Minute(), a.Second(), a.Nanosecond(), time.UTC)
	return last.AddDate(0, 0, min(0, a.Day()-last.Day()))
}
func monthsBetween(a, b time.Time) int {
	a, b = a.UTC(), b.UTC()
	return (b.Year()-a.Year())*12 + int(b.Month()-a.Month())
}
func deadline(start, base time.Time, v terms) stamp {
	switch v.Period {
	case "month":
		return at(month(start, monthsBetween(start, base)+int(v.PeriodCount)))
	case "day", "trial":
		return at(base.UTC().AddDate(0, 0, int(v.PeriodCount)))
	default:
		return stamp{}
	}
}

// 即使 Worker 停机多个月也只为当前窗口创建一条记录。
func window(start, now time.Time, rule string) (stamp, stamp) {
	anchor := start.UTC()
	if rule == "none" {
		return at(start), stamp{}
	}
	if rule == "calendar_month" {
		anchor = time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	n := monthsBetween(anchor, now)
	if month(anchor, n).After(now) {
		n--
	}
	left := month(anchor, n)
	if left.Before(start) {
		left = start
	}
	return at(left), at(month(anchor, n+1))
}

func remaining(quota, bonus, used int64) int64 {
	if bonus > math.MaxInt64-quota {
		return math.MaxInt64 - used
	}
	return max(0, quota+bonus-used)
}

// 调用方先锁订阅，再锁周期，避免换档和流量包并发时写入旧窗口。
func period(ctx context.Context, q *db.Queries, s sub, v terms, now time.Time) (db.TrafficPeriod, error) {
	p, err := q.LatestPeriod(ctx, s.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	if err == nil && (!p.EndsAt.Valid || p.EndsAt.Time.After(now)) {
		if !p.StartsAt.Time.Before(s.StartsAt.Time) {
			return p, nil
		}
		if err = q.EndPeriod(ctx, db.EndPeriodParams{ID: p.ID, EndsAt: s.StartsAt}); err != nil {
			return p, err
		}
	}
	left, right := window(s.StartsAt.Time, now, v.ResetRule)
	return q.AddPeriod(ctx, db.AddPeriodParams{SubscriptionID: s.ID, StartsAt: left, EndsAt: right, QuotaBytes: v.QuotaBytes})
}

func bonus(ctx context.Context, q *db.Queries, s sub, v terms, now time.Time, extra int64) error {
	p, err := period(ctx, q, s, v, now)
	if err != nil {
		return err
	}
	if extra > math.MaxInt64-p.QuotaBytes-p.BonusBytes {
		return auth.Conflict
	}
	return q.AddBonus(ctx, db.AddBonusParams{ID: p.ID, Extra: extra})
}

func (s *Service) Sweep(ctx context.Context) error {
	if _, err := s.q.ExpireIntents(ctx); err != nil {
		return err
	}
	if _, err := s.q.ExpireBatch(ctx); err != nil {
		return err
	}
	return s.tx(ctx, func(q *db.Queries) error {
		list, err := q.ResetDue(ctx)
		if err != nil || len(list) == 0 {
			return err
		}
		now, err := q.DBTime(ctx)
		if err != nil {
			return err
		}
		for _, row := range list {
			v, err := q.PlanTerms(ctx, row.VersionID)
			if err != nil {
				return err
			}
			if _, err = period(ctx, q, row, v, now.Time); err != nil {
				return err
			}
		}
		return nil
	})
}

// PeriodFor 返回 at 所在的流量周期，必要时按套餐规则补建当前之后的窗口。
// 调用方须已锁定订阅行。早于订阅开始或落在已被后续周期覆盖的空档时返回 NotFound。
func PeriodFor(ctx context.Context, q *db.Queries, id ID, at time.Time) (db.TrafficPeriod, error) {
	p, err := q.PeriodAt(ctx, db.PeriodAtParams{SubscriptionID: id, At: stamp{Time: at, Valid: true}})
	if !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	row, err := q.SubscriptionByID(ctx, id)
	if err != nil {
		return p, missing(err)
	}
	if at.Before(row.StartsAt.Time) {
		return p, auth.NotFound
	}
	latest, err := q.LatestPeriod(ctx, id)
	if err == nil && latest.StartsAt.Time.After(at) {
		return p, auth.NotFound
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	v, err := q.PlanTerms(ctx, row.VersionID)
	if err != nil {
		return p, err
	}
	return period(ctx, q, row, v, at)
}
