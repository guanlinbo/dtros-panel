package billing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/ledger"
	"dtros.panel/backend/internal/subscription"
)

// 管理端资金工具，见决策 0016。两项操作都需要 finance.adjust 与动态码，在同一事务内写账本、元数据与审计。

const financePermission = "finance.adjust"

// Adjustment 是余额调整结果。重放同一幂等键返回首次结果，不重复记账。
type Adjustment struct {
	ID            ID     `json:"id"`
	TransactionID ID     `json:"transaction_id"`
	Available     int64  `json:"available,string"`
	Currency      string `json:"currency"`
}

func validReason(v string) (string, bool) {
	v = strings.TrimSpace(v)
	return v, v != "" && utf8.RuneCountInString(v) <= 200 && !strings.ContainsAny(v, "\x00")
}

func adjustmentHash(user ID, currency string, amount int64, reason string) []byte {
	h := sha256.New()
	h.Write(user.Bytes[:])
	h.Write([]byte(currency))
	_ = binary.Write(h, binary.BigEndian, amount)
	h.Write([]byte(reason))
	return h.Sum(nil)
}

// Adjust 调整用户可用余额。amount 为正表示补发，为负表示扣回；对手方为 expense 科目。扣回后余额不得为负。
func (s *Service) Adjust(ctx context.Context, a auth.Actor, proof auth.Approval, user ID, key string, amount int64, currency, reason string) (Adjustment, error) {
	var out Adjustment
	reason, ok := validReason(reason)
	if !ok || !validKey(key) || !user.Valid || amount == 0 || amount > s.maxDeposit || amount < -s.maxDeposit || !validCurrency(currency) {
		return out, auth.Invalid
	}
	hash := adjustmentHash(user, currency, amount, reason)
	err := s.admin.Manage(ctx, a, proof, financePermission, "balance.adjust", func(q *db.Queries) (string, error) {
		prior, err := q.AdjustmentByKey(ctx, key)
		if err == nil {
			if !bytes.Equal(prior.RequestHash, hash) {
				return "", auth.Conflict
			}
			out = Adjustment{ID: prior.ID, TransactionID: prior.TransactionID, Currency: currency}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		} else {
			if _, err = q.LockUser(ctx, user); err != nil {
				return "", missing(err)
			}
			tx, err := ledger.Post(ctx, q, ledger.Posting{Key: "adjust:" + key, Currency: currency, Reason: "adjustment",
				Lines: []ledger.Line{{User: user, Kind: "available", Amount: amount}, {Kind: "expense", Amount: -amount}}})
			if err != nil {
				return "", err
			}
			id, err := q.AddAdjustment(ctx, db.AddAdjustmentParams{AdminID: a.ID, UserID: user, Currency: currency, Amount: amount,
				Reason: reason, IdempotencyKey: key, RequestHash: hash, TransactionID: tx})
			if err != nil {
				return "", err
			}
			out = Adjustment{ID: id, TransactionID: tx, Currency: currency}
		}
		balance, err := ledger.Balance(ctx, q, user, "available", currency)
		out.Available = balance
		return out.ID.String(), err
	})
	return out, err
}

// Complete 人工补单：管理员确认线下已收款，对 pending 或 expired 订单记一笔人工渠道收款，
// 再走与支付成功相同的入账、扣款与履约路径。幂等键作为人工渠道的外部流水号，重放返回同一结果。
// 任一步业务冲突（库存不足、优惠券已释放、用户不可用等）整体回滚并返回冲突，不留下半完成状态。
func (s *Service) Complete(ctx context.Context, a auth.Actor, proof auth.Approval, order ID, key, reason string) (ID, error) {
	var target ID
	reason, ok := validReason(reason)
	if !ok || !validKey(key) || !order.Valid {
		return target, auth.Invalid
	}
	err := s.admin.Manage(ctx, a, proof, financePermission, "order.manual_complete", func(q *db.Queries) (string, error) {
		o, err := q.AdminOrder(ctx, order)
		if err != nil {
			return "", missing(err)
		}
		if prior, err := q.ManualPaymentByOrder(ctx, o.ID); err == nil {
			// 同一订单已人工补单：同键视为重放，异键冲突。
			if prior.ExternalID.String != key {
				return "", auth.Conflict
			}
			if target, err = q.Fulfilled(ctx, o.ID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return "", err
			}
			return o.ID.String(), nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
		if o.State != "pending" && o.State != "expired" {
			return "", auth.Conflict
		}
		if _, err = q.LockUser(ctx, o.UserID); err != nil {
			return "", err
		}
		channel, err := q.ManualChannel(ctx)
		if err != nil {
			return "", err
		}
		if o.Kind != "deposit" {
			reserved, err := subscription.Reserve(ctx, q, o)
			if err != nil {
				return "", err
			}
			if err = q.SetReserved(ctx, db.SetReservedParams{ID: o.ID, Reserved: reserved}); err != nil {
				return "", err
			}
		}
		p, err := q.AddPayment(ctx, db.AddPaymentParams{OrderID: o.ID, ChannelID: channel, ExternalID: textOf(key), Amount: o.Amount, Currency: o.Currency, State: "succeeded"})
		if err != nil {
			return "", err
		}
		if err = q.AddManualPayment(ctx, db.AddManualPaymentParams{PaymentID: p.ID, AdminID: a.ID, OrderID: o.ID, Reason: reason}); err != nil {
			return "", err
		}
		if o.Amount > 0 {
			if err = credit(ctx, q, o.UserID, p.ID, o.ID, o.Amount, o.Currency); err != nil {
				return "", err
			}
		}
		if o.Kind == "deposit" {
			if err = q.Deliver(ctx, db.DeliverParams{OrderID: o.ID}); err != nil {
				return "", err
			}
			if err = q.SetOrderState(ctx, db.SetOrderStateParams{ID: o.ID, State: "completed"}); err != nil {
				return "", err
			}
			return o.ID.String(), q.RecordAdminIntent(ctx, db.RecordAdminIntentParams{OrderID: o.ID, State: "completed", AdminID: a.ID, Reason: "manual"})
		}
		if err = q.SetOrderState(ctx, db.SetOrderStateParams{ID: o.ID, State: "paid"}); err != nil {
			return "", err
		}
		if err = q.RecordAdminIntent(ctx, db.RecordAdminIntentParams{OrderID: o.ID, State: "paid", AdminID: a.ID, Reason: "manual"}); err != nil {
			return "", err
		}
		if err = spend(ctx, q, o); err != nil {
			return "", err
		}
		if target, err = subscription.Fulfil(ctx, q, o.ID); err != nil {
			return "", err
		}
		return o.ID.String(), s.accrue(ctx, q, o.ID)
	})
	return target, err
}
