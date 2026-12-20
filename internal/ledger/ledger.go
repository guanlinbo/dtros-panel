// Package ledger 写入复式账本凭证，供支付与推广领域在各自事务内调用。
package ledger

import (
	"bytes"
	"context"
	"slices"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

type ID = auth.ID

// Line 是一条分录。User 为空表示系统科目。金额为正表示该科目余额增加。
type Line struct {
	User   ID
	Kind   string
	Amount int64
}

// Posting 是一张凭证。Key 为全局唯一业务键，重复写入由唯一约束拒绝。
type Posting struct {
	Key, Currency, Reason string
	Order, Reversal       ID
	Lines                 []Line
}

// Account 返回科目 ID，不存在时创建。
func Account(ctx context.Context, q *db.Queries, user ID, kind, currency string) (ID, error) {
	if err := q.EnsureAccount(ctx, db.EnsureAccountParams{UserID: user, Kind: kind, Currency: currency}); err != nil {
		return ID{}, err
	}
	return q.FindAccount(ctx, db.FindAccountParams{UserID: user, Kind: kind, Currency: currency})
}

// Post 写入一张凭证。被扣减的用户科目按 ID 排序加锁，写入后余额为负则返回冲突并由调用方回滚。
// 系统科目只作对手方，不加锁也不校验余额。
func Post(ctx context.Context, q *db.Queries, p Posting) (ID, error) {
	ids := make([]ID, len(p.Lines))
	var debited []ID
	for i, l := range p.Lines {
		id, err := Account(ctx, q, l.User, l.Kind, p.Currency)
		if err != nil {
			return ID{}, err
		}
		ids[i] = id
		if l.User.Valid && l.Amount < 0 {
			debited = append(debited, id)
		}
	}
	slices.SortFunc(debited, func(a, b ID) int { return bytes.Compare(a.Bytes[:], b.Bytes[:]) })
	for _, id := range debited {
		if _, err := q.LockAccount(ctx, id); err != nil {
			return ID{}, err
		}
	}
	tx, err := q.AddPosting(ctx, db.AddPostingParams{BusinessKey: p.Key, Currency: p.Currency, OrderID: p.Order, ReversalOf: p.Reversal, Reason: p.Reason})
	if err != nil {
		return ID{}, err
	}
	for i, l := range p.Lines {
		if err = q.AddEntry(ctx, db.AddEntryParams{TransactionID: tx, AccountID: ids[i], Currency: p.Currency, Amount: l.Amount}); err != nil {
			return ID{}, err
		}
	}
	for _, id := range debited {
		balance, err := q.AccountBalance(ctx, id)
		if err != nil {
			return ID{}, err
		}
		if balance < 0 {
			return ID{}, auth.Conflict
		}
	}
	return tx, nil
}

// Balance 返回用户某科目余额，科目不存在时为 0。
func Balance(ctx context.Context, q *db.Queries, user ID, kind, currency string) (int64, error) {
	id, err := Account(ctx, q, user, kind, currency)
	if err != nil {
		return 0, err
	}
	return q.AccountBalance(ctx, id)
}
