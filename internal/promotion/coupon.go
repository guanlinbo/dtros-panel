package promotion

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

// Code 规范化券码：去空白、转大写，并校验字符集与长度。
func Code(raw string) (string, bool) {
	c := strings.ToUpper(strings.TrimSpace(raw))
	if len(c) < 4 || len(c) > 32 {
		return "", false
	}
	for _, r := range c {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return "", false
		}
	}
	return c, true
}

// Lock 按券码锁定优惠券。调用方须已锁定用户、尚未锁定订阅。任何不可用情形统一返回冲突，不区分券码是否存在。
func Lock(ctx context.Context, q *db.Queries, raw string) (db.Coupon, error) {
	code, ok := Code(raw)
	if !ok {
		return db.Coupon{}, auth.Conflict
	}
	c, err := q.LockCouponByCode(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, auth.Conflict
	}
	return c, err
}

// Target 是待优惠的订单要素。
type Target struct {
	User     ID
	Plan     ID
	Subtotal int64
	Currency string
	Now      time.Time
}

// rebate 计算折扣：百分比按基点向下取整，固定金额封顶，并保证至少支付 1 个最小单位。
func rebate(c db.Coupon, subtotal int64) int64 {
	d := c.Value
	if c.Kind == "percent" {
		n := new(big.Int).Mul(big.NewInt(subtotal), big.NewInt(c.Value))
		d = n.Quo(n, big.NewInt(10000)).Int64()
	}
	return max(0, min(d, subtotal-1))
}

// Discount 校验优惠券对目标订单是否可用并返回折扣金额。
func Discount(ctx context.Context, q *db.Queries, c db.Coupon, t Target) (int64, error) {
	if c.DisabledAt.Valid || t.Now.Before(c.StartsAt.Time) || !t.Now.Before(c.EndsAt.Time) || c.Currency != t.Currency ||
		t.Subtotal < c.Minimum || (c.PlanID.Valid && c.PlanID != t.Plan) || (c.UserID.Valid && c.UserID != t.User) {
		return 0, auth.Conflict
	}
	taken, err := q.CouponTaken(ctx, db.CouponTakenParams{CouponID: c.ID, UserID: t.User})
	if err != nil {
		return 0, err
	}
	if taken.Mine >= c.UserLimit || (c.TotalLimit.Valid && taken.Total >= c.TotalLimit.Int64) {
		return 0, auth.Conflict
	}
	if c.NewOnly {
		paid, err := q.HasPaidOrder(ctx, t.User)
		if err != nil {
			return 0, err
		}
		if paid {
			return 0, auth.Conflict
		}
	}
	d := rebate(c, t.Subtotal)
	if d <= 0 {
		return 0, auth.Conflict
	}
	return d, nil
}

// Reserve 记录订单占用的优惠券，状态由订单状态触发器维护。
func Reserve(ctx context.Context, q *db.Queries, coupon, order ID) error {
	return q.AddCouponUse(ctx, db.AddCouponUseParams{CouponID: coupon, OrderID: order})
}

type NewCoupon struct {
	Code       string             `json:"code"`
	Kind       string             `json:"kind"`
	Value      int64              `json:"value,string"`
	Currency   string             `json:"currency"`
	Minimum    int64              `json:"minimum,string"`
	PlanID     ID                 `json:"plan_id"`
	UserID     ID                 `json:"user_id"`
	NewOnly    bool               `json:"new_only"`
	TotalLimit *int64             `json:"total_limit"`
	UserLimit  int64              `json:"user_limit"`
	StartsAt   pgtype.Timestamptz `json:"starts_at"`
	EndsAt     pgtype.Timestamptz `json:"ends_at"`
}

func currency(c string) bool {
	return len(c) == 3 && strings.IndexFunc(c, func(r rune) bool { return r < 'A' || r > 'Z' }) < 0
}

func (s *Service) AddCoupon(ctx context.Context, a auth.Actor, proof auth.Approval, n NewCoupon) (ID, error) {
	var id ID
	code, ok := Code(n.Code)
	if !ok || n.Code != code || !currency(n.Currency) || n.Value <= 0 || (n.Kind == "percent" && n.Value > 10000) || (n.Kind != "percent" && n.Kind != "fixed") ||
		n.Minimum < 0 || n.UserLimit < 1 || (n.TotalLimit != nil && *n.TotalLimit < 1) || !n.StartsAt.Valid || !n.EndsAt.Valid || !n.StartsAt.Time.Before(n.EndsAt.Time) {
		return id, auth.Invalid
	}
	p := db.AddCouponParams{Code: code, Kind: n.Kind, Value: n.Value, Currency: n.Currency, Minimum: n.Minimum, PlanID: n.PlanID, UserID: n.UserID,
		NewOnly: n.NewOnly, UserLimit: n.UserLimit, StartsAt: n.StartsAt, EndsAt: n.EndsAt}
	if n.TotalLimit != nil {
		p.TotalLimit = pgtype.Int8{Int64: *n.TotalLimit, Valid: true}
	}
	err := s.admin.Manage(ctx, a, proof, "affiliate.manage", "coupon.create", func(q *db.Queries) (string, error) {
		var err error
		id, err = q.AddCoupon(ctx, p)
		return id.String(), err
	})
	return id, err
}

func (s *Service) DisableCoupon(ctx context.Context, a auth.Actor, proof auth.Approval, id ID) error {
	return s.admin.Manage(ctx, a, proof, "affiliate.manage", "coupon.disable", func(q *db.Queries) (string, error) {
		n, err := q.DisableCoupon(ctx, id)
		if err == nil && n == 0 {
			err = auth.NotFound
		}
		return id.String(), err
	})
}

type CouponView struct {
	ID         ID                 `json:"id"`
	CreatedAt  pgtype.Timestamptz `json:"created_at"`
	Code       string             `json:"code"`
	Kind       string             `json:"kind"`
	Value      int64              `json:"value,string"`
	Currency   string             `json:"currency"`
	Minimum    int64              `json:"minimum,string"`
	PlanID     ID                 `json:"plan_id"`
	UserID     ID                 `json:"user_id"`
	NewOnly    bool               `json:"new_only"`
	TotalLimit pgtype.Int8        `json:"total_limit"`
	UserLimit  int64              `json:"user_limit"`
	StartsAt   pgtype.Timestamptz `json:"starts_at"`
	EndsAt     pgtype.Timestamptz `json:"ends_at"`
	DisabledAt pgtype.Timestamptz `json:"disabled_at"`
	Taken      int64              `json:"taken"`
}

func (s *Service) Coupons(ctx context.Context, a auth.Actor, cursor ID) ([]CouponView, error) {
	if err := s.admin.Check(ctx, a, "affiliate.manage"); err != nil {
		return nil, err
	}
	rows, err := s.q.AdminCoupons(ctx, cursor)
	out := make([]CouponView, 0, len(rows))
	for _, r := range rows {
		out = append(out, CouponView{r.ID, r.CreatedAt, r.Code, r.Kind, r.Value, r.Currency, r.Minimum, r.PlanID, r.UserID, r.NewOnly,
			r.TotalLimit, r.UserLimit, r.StartsAt, r.EndsAt, r.DisabledAt, r.Taken})
	}
	return out, err
}
