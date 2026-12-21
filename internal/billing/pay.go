package billing

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/subscription"
)

type Payment struct {
	ID         ID                 `json:"id"`
	OrderID    ID                 `json:"order_id"`
	ChannelID  ID                 `json:"channel_id"`
	ExternalID string             `json:"external_id"`
	Amount     int64              `json:"amount,string"`
	Fee        int64              `json:"fee,string"`
	Currency   string             `json:"currency"`
	State      string             `json:"state"`
	ExpiresAt  pgtype.Timestamptz `json:"expires_at"`
}

func view(p db.Payment, expires pgtype.Timestamptz) Payment {
	return Payment{p.ID, p.OrderID, p.ChannelID, p.ExternalID.String, p.Amount, p.Fee, p.Currency, p.State, expires}
}

// fee 按基点向下取整，拆分计算避免乘法溢出。
func fee(amount int64, bps int32) int64 {
	b := int64(bps)
	return amount/10000*b + amount%10000*b/10000
}

func validKey(key string) bool {
	return len(key) >= 8 && len(key) <= 128 && strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) < 0
}

func payable(ctx context.Context, q *db.Queries, user, order ID) (db.Order, error) {
	if err := activeUser(ctx, q, user); err != nil {
		return db.Order{}, err
	}
	o, err := q.LockOrder(ctx, db.LockOrderParams{ID: order, UserID: user})
	if err != nil {
		return o, missing(err)
	}
	now, err := q.DBTime(ctx)
	if err != nil {
		return o, err
	}
	if o.State == "pending" && !now.Time.Before(o.ExpiresAt.Time) {
		return o, auth.Conflict
	}
	return o, nil
}

// PayBalance 在一个事务内预留库存、记录余额支付、扣款并履约。任一步失败整体回滚，订单保持 pending。
func (s *Service) PayBalance(ctx context.Context, user, order ID) (ID, error) {
	var target ID
	err := s.tx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		var err error
		target, err = s.payBalance(ctx, q, user, order)
		return err
	})
	return target, err
}

// payBalance 是 PayBalance 的事务内实现，自动续费在同一事务内复用。
func (s *Service) payBalance(ctx context.Context, q *db.Queries, user, order ID) (ID, error) {
	o, err := payable(ctx, q, user, order)
	if err != nil {
		return ID{}, err
	}
	if o.State != "pending" || o.Kind == "deposit" {
		return ID{}, auth.Conflict
	}
	reserved, err := subscription.Reserve(ctx, q, o)
	if err != nil {
		return ID{}, err
	}
	if err = q.SetReserved(ctx, db.SetReservedParams{ID: o.ID, Reserved: reserved}); err != nil {
		return ID{}, err
	}
	channel, err := q.BalanceChannel(ctx)
	if err != nil {
		return ID{}, err
	}
	if _, err = q.AddPayment(ctx, db.AddPaymentParams{OrderID: o.ID, ChannelID: channel, Amount: o.Amount, Currency: o.Currency, State: "succeeded"}); err != nil {
		return ID{}, err
	}
	if err = transition(ctx, q, o.ID, "paid", "balance"); err != nil {
		return ID{}, err
	}
	if err = spend(ctx, q, o); err != nil {
		return ID{}, err
	}
	target, err := subscription.Fulfil(ctx, q, o.ID)
	if err != nil {
		return ID{}, err
	}
	return target, s.accrue(ctx, q, o.ID)
}

// Start 为订单创建外部渠道的待支付记录。重复调用返回同一记录，换渠道冲突。
func (s *Service) Start(ctx context.Context, user, order, channel ID) (Payment, error) {
	var out Payment
	if !channel.Valid {
		return out, auth.Invalid
	}
	err := s.tx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		o, err := payable(ctx, q, user, order)
		if err != nil {
			return err
		}
		ch, err := q.Channel(ctx, channel)
		if err != nil {
			return missing(err)
		}
		if ch.Provider == "balance" {
			return auth.Invalid
		}
		if o.State == "paying" {
			p, err := q.PendingPayment(ctx, o.ID)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && p.ChannelID != channel {
				return auth.Conflict
			}
			out = view(p, o.ExpiresAt)
			return err
		}
		if o.State != "pending" || !ch.Enabled {
			return auth.Conflict
		}
		reserved, err := subscription.Reserve(ctx, q, o)
		if err != nil {
			return err
		}
		if err = q.StartPaying(ctx, db.StartPayingParams{ID: o.ID, Reserved: reserved, Minutes: s.payMinutes}); err != nil {
			return err
		}
		if err = record(ctx, q, o.ID, "paying", "payment"); err != nil {
			return err
		}
		p, err := q.AddPayment(ctx, db.AddPaymentParams{OrderID: o.ID, ChannelID: ch.ID, ExternalID: textOf("mock_" + rand.Text()),
			Amount: o.Amount, Currency: o.Currency, Fee: fee(o.Amount, ch.FeeBps), State: "pending"})
		if err != nil {
			return err
		}
		o, err = q.LockOrder(ctx, db.LockOrderParams{ID: o.ID, UserID: user})
		out = view(p, o.ExpiresAt)
		return err
	})
	return out, err
}

// Cancel 取消待支付或支付中的订单并释放库存。之后到达的成功回调只入钱包。
func (s *Service) Cancel(ctx context.Context, user, order ID) error {
	return s.tx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		o, err := q.LockOrder(ctx, db.LockOrderParams{ID: order, UserID: user})
		if err != nil {
			return missing(err)
		}
		if o.State != "pending" && o.State != "paying" {
			return auth.Conflict
		}
		if err = subscription.Release(ctx, q, o); err != nil {
			return err
		}
		return transition(ctx, q, o.ID, "cancelled", "user")
	})
}

type deposit struct {
	Kind     string `json:"kind"`
	User     ID     `json:"user_id"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// Deposit 创建充值订单。幂等键与套餐订单共用同一命名空间。
func (s *Service) Deposit(ctx context.Context, user ID, key string, amount int64, currency string) (subscription.Intent, error) {
	var o db.Order
	if !validKey(key) || amount <= 0 || amount > s.maxDeposit || !validCurrency(currency) {
		return subscription.Intent{}, auth.Invalid
	}
	snap, err := json.Marshal(deposit{"deposit", user, amount, currency})
	if err != nil {
		return subscription.Intent{}, err
	}
	hash := sha256.Sum256(snap)
	err = s.tx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := activeUser(ctx, q, user); err != nil {
			return err
		}
		var err error
		o, err = q.Intent(ctx, db.IntentParams{UserID: user, IdempotencyKey: key})
		if err == nil {
			if !bytes.Equal(o.RequestHash, hash[:]) {
				return auth.Conflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		o, err = q.NewIntent(ctx, db.NewIntentParams{Number: rand.Text(), UserID: user, Kind: "deposit", Subtotal: amount, Currency: currency, Snapshot: snap, IdempotencyKey: key, RequestHash: hash[:]})
		if err != nil {
			return err
		}
		return record(ctx, q, o.ID, "pending", "deposit")
	})
	return subscription.Intent{ID: o.ID, Number: o.Number, State: o.State, Amount: o.Amount, Currency: o.Currency, ExpiresAt: o.ExpiresAt}, err
}

func validCurrency(c string) bool {
	return len(c) == 3 && strings.IndexFunc(c, func(r rune) bool { return r < 'A' || r > 'Z' }) < 0
}

func (s *Service) Orders(ctx context.Context, user, target, cursor ID) ([]db.UserOrdersRow, error) {
	return s.q.UserOrders(ctx, db.UserOrdersParams{UserID: user, Target: target, CursorID: cursor})
}

func (s *Service) Order(ctx context.Context, user, id ID) (db.UserOrdersRow, error) {
	rows, err := s.Orders(ctx, user, id, ID{})
	if err != nil {
		return db.UserOrdersRow{}, err
	}
	if !id.Valid || len(rows) != 1 {
		return db.UserOrdersRow{}, auth.NotFound
	}
	return rows[0], nil
}

type Balance struct {
	Currency  string `json:"currency"`
	Available int64  `json:"available,string"`
}

func (s *Service) Wallet(ctx context.Context, user ID) ([]Balance, error) {
	rows, err := s.q.Wallet(ctx, user)
	out := make([]Balance, 0, len(rows))
	for _, r := range rows {
		out = append(out, Balance{r.Currency, r.Available})
	}
	return out, err
}

type Entry struct {
	ID        ID                 `json:"id"`
	CreatedAt pgtype.Timestamptz `json:"created_at"`
	Currency  string             `json:"currency"`
	Amount    int64              `json:"amount,string"`
	Reason    string             `json:"reason"`
	OrderID   ID                 `json:"order_id"`
}

func (s *Service) Entries(ctx context.Context, user, cursor ID) ([]Entry, error) {
	rows, err := s.q.WalletEntries(ctx, db.WalletEntriesParams{UserID: user, CursorID: cursor})
	out := make([]Entry, 0, len(rows))
	for _, r := range rows {
		out = append(out, Entry{r.ID, r.CreatedAt, r.Currency, r.Amount, r.Reason, r.OrderID})
	}
	return out, err
}

func (s *Service) OpenChannels(ctx context.Context) ([]db.OpenChannelsRow, error) {
	return s.q.OpenChannels(ctx)
}
