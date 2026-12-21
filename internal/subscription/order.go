package subscription

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/promotion"
)

type Request struct {
	Kind           string `json:"kind"`
	VersionID      ID     `json:"version_id"`
	SubscriptionID ID     `json:"subscription_id"`
}

// Checkout 是下单请求，Coupon 为可选券码。券码参与幂等摘要，未用券时摘要与旧版本一致。
type Checkout struct {
	Request
	Coupon string `json:"coupon,omitempty"`
}
type snapshot struct {
	Request
	User   ID    `json:"user_id"`
	Source ID    `json:"source_version_id"`
	Start  stamp `json:"source_start"`
}
type Intent struct {
	ID        ID     `json:"id"`
	Number    string `json:"number"`
	State     string `json:"state"`
	Discount  int64  `json:"discount,string"`
	Amount    int64  `json:"amount,string"`
	Currency  string `json:"currency"`
	ExpiresAt stamp  `json:"expires_at"`
}

func (r Request) valid() bool {
	if !r.VersionID.Valid {
		return false
	}
	switch r.Kind {
	case "purchase":
		return !r.SubscriptionID.Valid
	case "renew", "pack", "upgrade", "downgrade":
		return r.SubscriptionID.Valid
	default:
		return false
	}
}

type change struct {
	row            sub
	source, target terms
	now            time.Time
}

func (c change) allowed(kind string) bool {
	v, r, old := c.target, c.row, c.source
	if v.Price <= 0 || v.Period == "trial" || (kind == "pack") != (v.Period == "pack") {
		return false
	}
	if kind == "purchase" {
		return true
	}
	if r.StartsAt.Time.After(c.now) {
		return false
	}
	if kind == "renew" {
		return old.ID == v.ID && v.Renewable && r.ExpiresAt.Valid && (r.State == "active" || r.State == "expired")
	}
	if r.State != "active" || elapsed(r, c.now) {
		return false
	}
	switch kind {
	case "pack":
		return true
	case "upgrade":
		return old.Upgradable && v.Tier > old.Tier
	case "downgrade":
		return v.Tier < old.Tier
	}
	return false
}
func prepare(ctx context.Context, q *db.Queries, user ID, r Request, settle bool) (change, error) {
	var c change
	v, err := q.PlanTerms(ctx, r.VersionID)
	if err != nil {
		return c, missing(err)
	}
	c.target = v
	// 已支付交易使用下单时的版本，库存在开始支付时已预留。目录下架或改价不改变快照。
	if r.Kind != "renew" && !settle {
		if _, err = available(ctx, q, v); err != nil {
			return c, err
		}
	}
	if r.SubscriptionID.Valid {
		c.row, err = lock(ctx, q, user, r.SubscriptionID)
		if err != nil {
			return c, err
		}
		c.source, err = q.PlanTerms(ctx, c.row.VersionID)
		if err != nil {
			return c, err
		}
		if r.Kind == "upgrade" || r.Kind == "downgrade" {
			n, err := q.CountDevices(ctx, c.row.ID)
			if err != nil {
				return c, err
			}
			if n > v.DeviceLimit {
				return c, auth.Conflict
			}
		}
	}
	now, err := q.DBTime(ctx)
	if err != nil {
		return c, err
	}
	c.now = now.Time
	if !c.allowed(r.Kind) {
		return c, auth.Conflict
	}
	return c, nil
}

func (s *Service) Checkout(ctx context.Context, user ID, key string, in Checkout) (Intent, error) {
	var order db.Order
	err := s.tx(ctx, func(q *db.Queries) error {
		var err error
		order, err = CheckoutTx(ctx, q, user, key, in)
		return err
	})
	return Intent{order.ID, order.Number, order.State, order.Discount, order.Amount, order.Currency, order.ExpiresAt}, err
}

// CheckoutTx 在调用方事务内下单，供 Checkout 与自动续费共用。同一用户同一幂等键只产生一张订单，请求内容不同返回冲突。
func CheckoutTx(ctx context.Context, q *db.Queries, user ID, key string, in Checkout) (db.Order, error) {
	var order db.Order
	r := in.Request
	if !r.valid() || len(key) < 8 || len(key) > 128 || strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return order, auth.Invalid
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return order, err
	}
	hash := sha256.Sum256(payload)
	if err = activeUser(ctx, q, user); err != nil {
		return order, err
	}
	order, err = q.Intent(ctx, db.IntentParams{UserID: user, IdempotencyKey: key})
	if err == nil {
		if !bytes.Equal(order.RequestHash, hash[:]) {
			return order, auth.Conflict
		}
		return order, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return order, err
	}
	// 优惠券在订阅之前加锁，符合全局锁顺序。
	var coupon db.Coupon
	if in.Coupon != "" {
		if coupon, err = promotion.Lock(ctx, q, in.Coupon); err != nil {
			return order, err
		}
	}
	c, err := prepare(ctx, q, user, r, false)
	if err != nil {
		return order, err
	}
	var discount int64
	if coupon.ID.Valid {
		discount, err = promotion.Discount(ctx, q, coupon, promotion.Target{User: user, Plan: c.target.PlanID, Subtotal: c.target.Price, Currency: c.target.Currency, Now: c.now})
		if err != nil {
			return order, err
		}
	}
	data, err := json.Marshal(snapshot{r, user, c.row.VersionID, c.row.StartsAt})
	if err != nil {
		return order, err
	}
	order, err = q.NewIntent(ctx, db.NewIntentParams{Number: rand.Text(), UserID: user, Kind: r.Kind, VersionID: r.VersionID, SubscriptionID: r.SubscriptionID, Subtotal: c.target.Price, Discount: discount, Currency: c.target.Currency, Snapshot: data, IdempotencyKey: key, RequestHash: hash[:]})
	if err != nil {
		return order, err
	}
	if coupon.ID.Valid {
		if err = promotion.Reserve(ctx, q, coupon.ID, order.ID); err != nil {
			return order, err
		}
	}
	return order, q.RecordIntent(ctx, db.RecordIntentParams{OrderID: order.ID, State: "pending", Reason: "checkout"})
}

// ApplyPaid 只供支付服务在同一事务内调用。任何错误都必须回滚外层事务。
func ApplyPaid(ctx context.Context, tx pgx.Tx, id ID) (ID, error) {
	return Fulfil(ctx, db.New(tx), id)
}

// Fulfil 与 ApplyPaid 相同，供已持有 Queries 事务句柄的调用方使用。
func Fulfil(ctx context.Context, q *db.Queries, id ID) (ID, error) {
	o, err := q.LockIntent(ctx, id)
	if err != nil {
		return ID{}, missing(err)
	}
	if o.State == "completed" {
		return q.Fulfilled(ctx, id)
	}
	var snap snapshot
	if o.State != "paid" || json.Unmarshal(o.Snapshot, &snap) != nil || !snap.valid() || snap.User != o.UserID || snap.Request != (Request{o.Kind, o.VersionID, o.SubscriptionID}) {
		return ID{}, auth.Conflict
	}
	paid, err := q.Paid(ctx, db.PaidParams{OrderID: id, Amount: o.Amount, Currency: o.Currency})
	if err != nil {
		return ID{}, err
	}
	if !paid {
		return ID{}, auth.Conflict
	}
	// 有折扣的订单必须仍持有优惠券占用记录。
	if o.Discount != 0 {
		use, err := q.OrderCouponUse(ctx, id)
		if err != nil || use != "reserved" {
			return ID{}, auth.Conflict
		}
	}
	if err = activeUser(ctx, q, o.UserID); err != nil {
		return ID{}, err
	}
	c, err := prepare(ctx, q, o.UserID, snap.Request, true)
	if err != nil {
		return ID{}, err
	}
	if c.target.Price != o.Subtotal || c.target.Currency != o.Currency || c.row.VersionID != snap.Source || !c.row.StartsAt.Time.Equal(snap.Start.Time) {
		return ID{}, auth.Conflict
	}
	target, err := c.apply(ctx, q, o)
	if err != nil {
		return ID{}, err
	}
	if err = q.Deliver(ctx, db.DeliverParams{OrderID: id, SubscriptionID: target}); err != nil {
		return ID{}, err
	}
	if err = q.CompleteIntent(ctx, id); err != nil {
		return ID{}, err
	}
	return target, q.RecordIntent(ctx, db.RecordIntentParams{OrderID: id, State: "completed", Reason: "delivered"})
}

func (c change) apply(ctx context.Context, q *db.Queries, o db.Order) (ID, error) {
	row, v := c.row, c.target
	switch o.Kind {
	case "purchase":
		return create(ctx, q, o.UserID, v, c.now, o.Kind)
	case "pack":
		if err := bonus(ctx, q, row, c.source, c.now, v.QuotaBytes); err != nil {
			return ID{}, err
		}
		return row.ID, record(ctx, q, row, o.Kind)
	case "renew":
		if !elapsed(row, c.now) && row.State == "active" {
			row.ExpiresAt = deadline(row.StartsAt.Time, row.ExpiresAt.Time, v)
			return row.ID, save(ctx, q, row, o.Kind)
		}
	}
	row.StartsAt = at(c.now)
	row.ExpiresAt = deadline(c.now, c.now, v)
	row.VersionID = v.ID
	row.State = "active"
	row.AutoRenew = false
	if _, err := period(ctx, q, row, v, c.now); err != nil {
		return ID{}, err
	}
	return row.ID, save(ctx, q, row, o.Kind)
}
