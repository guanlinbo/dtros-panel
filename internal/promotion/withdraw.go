package promotion

import (
	"context"
	"crypto/subtle"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/ledger"
)

const maxAmount = 1_000_000_000_000

func validKey(key string) bool {
	return len(key) >= 8 && len(key) <= 128 && strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) < 0
}

// Transfer 把佣金余额转入钱包用于消费，不受提现开关影响。同一幂等键重放返回成功，换金额或币种返回冲突。
func (s *Service) Transfer(ctx context.Context, user ID, key string, amount int64, cur string) error {
	if !validKey(key) || amount <= 0 || amount > maxAmount || !currency(cur) {
		return auth.Invalid
	}
	business := "transfer:" + user.String() + ":" + key
	reason := "transfer:" + strconv.FormatInt(amount, 10) + ":" + cur
	return s.tx(ctx, func(q *db.Queries) error {
		if err := activeUser(ctx, q, user); err != nil {
			return err
		}
		prior, err := q.PostingReason(ctx, business)
		if err == nil {
			if prior != reason {
				return auth.Conflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		_, err = ledger.Post(ctx, q, ledger.Posting{Key: business, Currency: cur, Reason: reason,
			Lines: []ledger.Line{{User: user, Kind: "commission", Amount: -amount}, {User: user, Kind: "available", Amount: amount}}})
		return err
	})
}

type Withdrawal struct {
	ID          ID                 `json:"id"`
	CreatedAt   pgtype.Timestamptz `json:"created_at"`
	UserID      ID                 `json:"user_id"`
	Amount      int64              `json:"amount,string"`
	Currency    string             `json:"currency"`
	State       string             `json:"state"`
	ReviewerID  ID                 `json:"reviewer_id"`
	ReviewedAt  pgtype.Timestamptz `json:"reviewed_at"`
	Note        string             `json:"note"`
	Destination string             `json:"destination,omitempty"`
}

func label(user ID) string { return "withdrawal/" + user.String() }

func printable(s string, limit int) bool {
	return utf8.ValidString(s) && len(s) <= limit && strings.IndexFunc(s, func(r rune) bool { return r < 32 || r == 127 }) < 0
}

func withdrawal(w db.Withdrawal, destination string) Withdrawal {
	return Withdrawal{w.ID, w.CreatedAt, w.UserID, w.Amount, w.Currency, w.State, w.ReviewerID, w.ReviewedAt, w.Note, destination}
}

// Withdraw 申请佣金提现：仅在管理端开启提现时可用。佣金转入冻结，收款信息加密保存，每人同时只能有一笔待处理提现。
// 已存在的同键申请按原样返回，即使之后关闭了提现开关。
func (s *Service) Withdraw(ctx context.Context, user ID, key string, amount int64, cur, destination string) (Withdrawal, error) {
	var out Withdrawal
	if !validKey(key) || amount <= 0 || amount > maxAmount || !currency(cur) || strings.TrimSpace(destination) == "" || !printable(destination, 256) {
		return out, auth.Invalid
	}
	sealed, err := s.ring.Seal(label(user), []byte(destination))
	if err != nil {
		return out, err
	}
	err = s.tx(ctx, func(q *db.Queries) error {
		if err := activeUser(ctx, q, user); err != nil {
			return err
		}
		prior, err := q.WithdrawalByKey(ctx, db.WithdrawalByKeyParams{UserID: user, RequestKey: key})
		if err == nil {
			plain, err := s.ring.Open(label(user), prior.Destination)
			if err != nil || prior.Amount != amount || prior.Currency != cur || subtle.ConstantTimeCompare(plain, []byte(destination)) != 1 {
				return auth.Conflict
			}
			out = withdrawal(prior, "")
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		on, err := withdrawable(ctx, q)
		if err != nil {
			return err
		}
		if !on {
			return auth.Forbidden
		}
		w, err := q.AddWithdrawal(ctx, db.AddWithdrawalParams{UserID: user, Amount: amount, Currency: cur, RequestKey: key, Destination: sealed})
		if err != nil {
			return err
		}
		if _, err = ledger.Post(ctx, q, ledger.Posting{Key: "withdraw:" + w.ID.String(), Currency: cur, Reason: "withdraw",
			Lines: []ledger.Line{{User: user, Kind: "commission", Amount: -amount}, {User: user, Kind: "frozen", Amount: amount}}}); err != nil {
			return err
		}
		out = withdrawal(w, "")
		return nil
	})
	return out, err
}

func (s *Service) Withdrawals(ctx context.Context, user, cursor ID) ([]Withdrawal, error) {
	rows, err := s.q.UserWithdrawals(ctx, db.UserWithdrawalsParams{UserID: user, CursorID: cursor})
	out := make([]Withdrawal, 0, len(rows))
	for _, r := range rows {
		out = append(out, Withdrawal{ID: r.ID, CreatedAt: r.CreatedAt, UserID: user, Amount: r.Amount, Currency: r.Currency, State: r.State, ReviewedAt: r.ReviewedAt, Note: r.Note})
	}
	return out, err
}

func (s *Service) AdminWithdrawals(ctx context.Context, a auth.Actor, state string, cursor ID) ([]Withdrawal, error) {
	if err := s.admin.Check(ctx, a, "affiliate.manage"); err != nil {
		return nil, err
	}
	switch state {
	case "", "pending", "approved", "rejected", "paid":
	default:
		return nil, auth.Invalid
	}
	rows, err := s.q.AdminWithdrawals(ctx, db.AdminWithdrawalsParams{State: pgtype.Text{String: state, Valid: state != ""}, CursorID: cursor})
	out := make([]Withdrawal, 0, len(rows))
	for _, r := range rows {
		out = append(out, Withdrawal{r.ID, r.CreatedAt, r.UserID, r.Amount, r.Currency, r.State, r.ReviewerID, r.ReviewedAt, r.Note, ""})
	}
	return out, err
}

// Withdrawal 返回含解密收款信息的提现详情，仅供有权限的管理员处理打款。
func (s *Service) Withdrawal(ctx context.Context, a auth.Actor, id ID) (Withdrawal, error) {
	if err := s.admin.Check(ctx, a, "affiliate.manage"); err != nil {
		return Withdrawal{}, err
	}
	w, err := s.q.FindWithdrawal(ctx, id)
	if err != nil {
		return Withdrawal{}, missing(err)
	}
	plain, err := s.ring.Open(label(w.UserID), w.Destination)
	return withdrawal(w, string(plain)), err
}

// Review 推进提现状态：pending 可批准或驳回，approved 可标记已打款或驳回。驳回退回佣金余额，打款记为资金流出。
// 面板不执行真实转账，paid 只记录管理员已在外部完成打款。
func (s *Service) Review(ctx context.Context, a auth.Actor, proof auth.Approval, id ID, action, note string) error {
	next := map[string]string{"approve": "approved", "reject": "rejected", "pay": "paid"}[action]
	if next == "" || !printable(note, 200) {
		return auth.Invalid
	}
	return s.admin.Manage(ctx, a, proof, "affiliate.manage", "withdrawal."+action, func(q *db.Queries) (string, error) {
		w, err := q.LockWithdrawal(ctx, id)
		if err != nil {
			return "", missing(err)
		}
		allowed := w.State == "pending" && next != "paid" || w.State == "approved" && next != "approved"
		if !allowed {
			return "", auth.Conflict
		}
		switch next {
		case "rejected":
			original, err := q.PostingByKey(ctx, "withdraw:"+w.ID.String())
			if err != nil {
				return "", err
			}
			if _, err = ledger.Post(ctx, q, ledger.Posting{Key: "withdraw-reject:" + w.ID.String(), Currency: w.Currency, Reason: "withdraw_reject", Reversal: original,
				Lines: []ledger.Line{{User: w.UserID, Kind: "frozen", Amount: -w.Amount}, {User: w.UserID, Kind: "commission", Amount: w.Amount}}}); err != nil {
				return "", err
			}
		case "paid":
			if _, err = ledger.Post(ctx, q, ledger.Posting{Key: "withdraw-paid:" + w.ID.String(), Currency: w.Currency, Reason: "withdraw_paid",
				Lines: []ledger.Line{{User: w.UserID, Kind: "frozen", Amount: -w.Amount}, {Kind: "clearing", Amount: w.Amount}}}); err != nil {
				return "", err
			}
		}
		return w.ID.String(), q.ReviewWithdrawal(ctx, db.ReviewWithdrawalParams{ID: w.ID, State: next, ReviewerID: a.ID, Note: note})
	})
}
