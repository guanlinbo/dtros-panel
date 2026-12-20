package billing

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/subscription"
)

// 回调时间戳允许的最大偏差。
const skew = 5 * time.Minute

type Event struct {
	EventID    string `json:"event_id"`
	ExternalID string `json:"external_id"`
	State      string `json:"state"`
	Amount     int64  `json:"amount,string"`
	Currency   string `json:"currency"`
}

func printable(s string) bool {
	return len(s) > 0 && len(s) <= 128 && strings.IndexFunc(s, func(r rune) bool { return r < 33 || r > 126 }) < 0
}

func (e Event) valid() bool {
	return printable(e.EventID) && printable(e.ExternalID) && (e.State == "succeeded" || e.State == "failed") && e.Amount >= 0 && validCurrency(e.Currency)
}

// Sign 计算 Mock 渠道签名，供开发工具和测试模拟渠道方使用。
func Sign(secret []byte, timestamp string, body []byte) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(timestamp))
	m.Write([]byte{'.'})
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Service) verify(secret []byte, timestamp, signature string, body []byte) error {
	sec, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || timestamp != strconv.FormatInt(sec, 10) {
		return auth.Denied
	}
	if d := s.now().Sub(time.Unix(sec, 0)); d > skew || d < -skew {
		return auth.Denied
	}
	if !hmac.Equal([]byte(Sign(secret, timestamp, body)), []byte(signature)) {
		return auth.Denied
	}
	return nil
}

// Callback 处理渠道回调。先验签再解析，报文只保存摘要。事件键去重，同键不同报文冲突。
func (s *Service) Callback(ctx context.Context, channel ID, timestamp, signature string, body []byte) error {
	ch, err := s.q.Channel(ctx, channel)
	if err != nil {
		return missing(err)
	}
	if ch.Provider != "mock" || !ch.Enabled {
		return auth.NotFound
	}
	secret, ok := s.secrets[ch.SecretRef]
	if !ok {
		return auth.Unavailable
	}
	if err = s.verify(secret, timestamp, signature, body); err != nil {
		return err
	}
	var e Event
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if dec.Decode(&e) != nil || dec.Decode(new(any)) != io.EOF || !e.valid() {
		return auth.Invalid
	}
	digest := sha256.Sum256(body)
	found, err := s.q.FindPayment(ctx, db.FindPaymentParams{ChannelID: ch.ID, ExternalID: textOf(e.ExternalID)})
	if err != nil {
		return missing(err)
	}
	return s.tx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		// 回调不检查账户状态：已收款项必须入账，封禁用户的资金也留在其钱包。
		if _, err := q.LockUser(ctx, found.UserID); err != nil {
			return err
		}
		event, err := q.AddEvent(ctx, db.AddEventParams{ChannelID: ch.ID, EventKey: e.EventID, PayloadHash: digest[:]})
		if errors.Is(err, pgx.ErrNoRows) {
			prior, err := q.LockEvent(ctx, db.LockEventParams{ChannelID: ch.ID, EventKey: e.EventID})
			if err != nil {
				return err
			}
			if !bytes.Equal(prior.PayloadHash, digest[:]) {
				return auth.Conflict
			}
			if prior.ProcessedAt.Valid {
				return nil
			}
			event = prior.ID
		} else if err != nil {
			return err
		}
		p, err := q.LockPayment(ctx, found.ID)
		if err != nil {
			return err
		}
		if err = s.apply(ctx, tx, q, p, found.UserID, e); err != nil {
			return err
		}
		return q.MarkEvent(ctx, event)
	})
}

func (s *Service) apply(ctx context.Context, tx pgx.Tx, q *db.Queries, p db.Payment, user ID, e Event) error {
	discrepancy := func() error {
		return q.AddReconciliation(ctx, db.AddReconciliationParams{PaymentID: p.ID, ObservedAmount: e.Amount, ObservedState: e.State})
	}
	switch {
	case e.Amount != p.Amount || e.Currency != p.Currency:
		return discrepancy()
	case e.State == p.State:
		return nil
	case p.State == "succeeded":
		return discrepancy()
	case e.State == "failed":
		if err := q.SetPaymentState(ctx, db.SetPaymentStateParams{ID: p.ID, State: "failed"}); err != nil {
			return err
		}
		o, err := q.AdminOrder(ctx, p.OrderID)
		if err != nil || o.State != "paying" {
			return err
		}
		if err = subscription.Release(ctx, q, o); err != nil {
			return err
		}
		return transition(ctx, q, o.ID, "failed", "payment_failed")
	}
	return s.settle(ctx, tx, q, p, user)
}

// settle 先把到账记入钱包，再在保存点内扣款履约。业务冲突只回滚保存点，资金保留在钱包。
func (s *Service) settle(ctx context.Context, tx pgx.Tx, q *db.Queries, p db.Payment, user ID) error {
	if err := q.SetPaymentState(ctx, db.SetPaymentStateParams{ID: p.ID, State: "succeeded"}); err != nil {
		return err
	}
	if p.Amount > 0 {
		if err := credit(ctx, q, user, p.ID, p.OrderID, p.Amount, p.Currency); err != nil {
			return err
		}
	}
	o, err := q.AdminOrder(ctx, p.OrderID)
	if err != nil || o.State != "paying" {
		return err
	}
	if o.Kind == "deposit" {
		if err = q.Deliver(ctx, db.DeliverParams{OrderID: o.ID}); err != nil {
			return err
		}
		return transition(ctx, q, o.ID, "completed", "deposit")
	}
	err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		qs := db.New(sp)
		if err := transition(ctx, qs, o.ID, "paid", "payment"); err != nil {
			return err
		}
		if err := spend(ctx, qs, o); err != nil {
			return err
		}
		if _, err := subscription.Fulfil(ctx, qs, o.ID); err != nil {
			return err
		}
		return s.accrue(ctx, qs, o.ID)
	})
	if !businessFault(err) {
		return err
	}
	if err = subscription.Release(ctx, q, o); err != nil {
		return err
	}
	return transition(ctx, q, o.ID, "failed", "fulfil_conflict")
}

func businessFault(err error) bool {
	return errors.Is(err, auth.Conflict) || errors.Is(err, auth.NotFound) || errors.Is(err, auth.Forbidden) || errors.Is(err, auth.Invalid)
}

// Sweep 把超时的支付中订单置为过期并释放预留库存。待支付记录保持 pending，迟到成功回调仍可入钱包。
func (s *Service) Sweep(ctx context.Context) error {
	return s.tx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		due, err := q.DueOrders(ctx)
		if err != nil {
			return err
		}
		for _, o := range due {
			if err = subscription.Release(ctx, q, o); err != nil {
				return err
			}
			if err = transition(ctx, q, o.ID, "expired", "deadline"); err != nil {
				return err
			}
		}
		return nil
	})
}
