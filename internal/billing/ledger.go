package billing

import (
	"context"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/ledger"
)

// credit 把外部到账记入用户钱包。
func credit(ctx context.Context, q *db.Queries, user, payment, order ID, amount int64, currency string) error {
	_, err := ledger.Post(ctx, q, ledger.Posting{Key: "payment:" + payment.String(), Currency: currency, Reason: "payment", Order: order,
		Lines: []ledger.Line{{User: user, Kind: "available", Amount: amount}, {Kind: "clearing", Amount: -amount}}})
	return err
}

// spend 从用户钱包扣除订单金额并确认收入。
func spend(ctx context.Context, q *db.Queries, o db.Order) error {
	_, err := ledger.Post(ctx, q, ledger.Posting{Key: "order:" + o.ID.String(), Currency: o.Currency, Reason: "order:" + o.Kind, Order: o.ID,
		Lines: []ledger.Line{{User: o.UserID, Kind: "available", Amount: -o.Amount}, {Kind: "revenue", Amount: o.Amount}}})
	return err
}
