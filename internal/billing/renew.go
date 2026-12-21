package billing

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/notify"
	"dtros.panel/backend/internal/subscription"
)

// 自动续费参数，见决策 0015：到期前 24 小时开始，同一到期周期最多 3 次，间隔至少 8 小时，每轮最多 20 个订阅。
const (
	renewWindow   = 24 * time.Hour
	renewRetry    = 8 * time.Hour
	renewAttempts = 3
	renewBatch    = 20
)

// 失败原因的通知文本。
var renewReasons = map[string]string{
	"insufficient": "钱包余额不足",
	"unavailable":  "当前套餐不支持续费",
	"failed":       "处理失败，系统会稍后重试",
}

// Renewal 是最近一次自动续费尝试。
type Renewal struct {
	CreatedAt time.Time `json:"created_at"`
	PeriodEnd time.Time `json:"period_end"`
	Attempt   int16     `json:"attempt"`
	Outcome   string    `json:"outcome"`
}

// Renew 为到期窗口内开启自动续费的订阅从余额续费，返回成功续费的数量。单个订阅失败不影响其他订阅。
func (s *Service) Renew(ctx context.Context) (int, error) {
	due, err := s.q.RenewalDue(ctx, db.RenewalDueParams{WindowSeconds: int32(renewWindow / time.Second), RetrySeconds: int32(renewRetry / time.Second),
		MaxAttempts: renewAttempts, Batch: renewBatch})
	if err != nil {
		return 0, err
	}
	renewed := 0
	var errs []error
	for _, d := range due {
		ok, err := s.renewOne(ctx, d)
		if err != nil {
			errs = append(errs, err)
		}
		if ok {
			renewed++
		}
	}
	return renewed, errors.Join(errs...)
}

// errSkip 表示订阅已不再满足自动续费条件（已续费、已关闭开关或状态改变），不记录尝试。
var errSkip = errors.New("renewal no longer due")

func (s *Service) renewOne(ctx context.Context, d db.RenewalDueRow) (bool, error) {
	attempt := int16(d.Attempts + 1)
	period := strconv.FormatInt(d.ExpiresAt.Time.Unix(), 10)
	key := "auto-renew:" + d.ID.String() + ":" + period + ":" + strconv.Itoa(int(attempt))
	err := s.tx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		row, err := q.LockRenewal(ctx, db.LockRenewalParams{ID: d.ID, ExpiresAt: d.ExpiresAt})
		if errors.Is(err, pgx.ErrNoRows) {
			return errSkip
		}
		if err != nil {
			return err
		}
		order, err := subscription.CheckoutTx(ctx, q, row.UserID, key, subscription.Checkout{Request: subscription.Request{
			Kind: "renew", VersionID: row.VersionID, SubscriptionID: row.ID}})
		if err != nil {
			return err
		}
		if _, err = s.payBalance(ctx, q, row.UserID, order.ID); err != nil {
			return err
		}
		n, err := q.AddRenewalAttempt(ctx, db.AddRenewalAttemptParams{SubscriptionID: row.ID, PeriodEnd: d.ExpiresAt, Attempt: attempt, Outcome: "renewed", OrderID: order.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return auth.Conflict
		}
		next, err := q.LockOwned(ctx, db.LockOwnedParams{ID: row.ID, UserID: row.UserID})
		if err != nil {
			return err
		}
		return notify.Emit(ctx, q, row.UserID, "subscription.renewed", d.ID.String()+":"+period,
			map[string]string{"name": row.Name, "expires_at": stamp(next.ExpiresAt.Time)})
	})
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, errSkip):
		return false, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	return false, s.renewFailed(ctx, d, attempt, period)
}

// renewFailed 在续费事务回滚后归类失败原因，记录尝试并按“订阅＋到期时间＋原因”去重通知。
func (s *Service) renewFailed(ctx context.Context, d db.RenewalDueRow, attempt int16, period string) error {
	err := s.tx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		row, err := q.LockRenewal(ctx, db.LockRenewalParams{ID: d.ID, ExpiresAt: d.ExpiresAt})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		outcome := "failed"
		terms, err := q.PlanTerms(ctx, row.VersionID)
		if err != nil {
			return err
		}
		if !terms.Renewable || terms.Price <= 0 || terms.Period == "trial" || terms.Period == "pack" {
			outcome = "unavailable"
		} else {
			balance, err := q.AvailableBalance(ctx, db.AvailableBalanceParams{UserID: row.UserID, Currency: terms.Currency})
			if err != nil {
				return err
			}
			if balance < terms.Price {
				outcome = "insufficient"
			}
		}
		n, err := q.AddRenewalAttempt(ctx, db.AddRenewalAttemptParams{SubscriptionID: row.ID, PeriodEnd: d.ExpiresAt, Attempt: attempt, Outcome: outcome})
		if err != nil || n == 0 {
			return err
		}
		return notify.Emit(ctx, q, row.UserID, "subscription.renew_failed", d.ID.String()+":"+period+":"+outcome,
			map[string]string{"name": row.Name, "reason": renewReasons[outcome], "expires_at": stamp(d.ExpiresAt.Time)})
	})
	return err
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") }

// LastRenewal 返回本人订阅最近一次自动续费尝试，没有记录时返回 nil。
func (s *Service) LastRenewal(ctx context.Context, user, sub ID) (*Renewal, error) {
	if _, err := s.q.Owned(ctx, db.OwnedParams{ID: sub, UserID: user}); err != nil {
		return nil, missing(err)
	}
	r, err := s.q.LastRenewal(ctx, db.LastRenewalParams{SubscriptionID: sub, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &Renewal{r.CreatedAt.Time, r.PeriodEnd.Time, r.Attempt, r.Outcome}, nil
}
