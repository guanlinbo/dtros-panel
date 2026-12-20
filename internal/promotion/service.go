// Package promotion 实现优惠券、邀请返佣、佣金结算与可配置的佣金提现。
package promotion

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/ledger"
	"dtros.panel/backend/internal/platform/keys"
)

type ID = auth.ID

// Options 为新邀请码的默认返佣基点与佣金冻结小时数。是否允许提现由管理端设置决定。
type Options struct {
	FirstBps  int32
	RenewBps  int32
	HoldHours int32
}

func (o Options) Valid() bool {
	return o.FirstBps >= 0 && o.FirstBps <= 10000 && o.RenewBps >= 0 && o.RenewBps <= 10000 && o.HoldHours >= 0 && o.HoldHours <= 8760
}

type Service struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	admin *auth.Service
	ring  *keys.Ring
	opts  Options
}

func New(pool *pgxpool.Pool, admin *auth.Service, ring *keys.Ring, opts Options) *Service {
	return &Service{pool, db.New(pool), admin, ring, opts}
}

func (s *Service) tx(ctx context.Context, fn func(*db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(s.q.WithTx(tx)) })
}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.NotFound
	}
	return err
}

func activeUser(ctx context.Context, q *db.Queries, user ID) error {
	u, err := q.LockUser(ctx, user)
	if err != nil {
		return missing(err)
	}
	if u.Status != "active" || !u.VerifiedAt.Valid {
		return auth.Forbidden
	}
	return nil
}

const maxInvites = 20

type Invite struct {
	ID        ID     `json:"id"`
	Code      string `json:"code"`
	FirstBps  int32  `json:"first_bps"`
	RenewBps  int32  `json:"renew_bps"`
	Referrals int64  `json:"referrals"`
}

// AddInvite 生成邀请码并快照当前默认返佣基点。
func (s *Service) AddInvite(ctx context.Context, user ID) (Invite, error) {
	var out Invite
	err := s.tx(ctx, func(q *db.Queries) error {
		if err := activeUser(ctx, q, user); err != nil {
			return err
		}
		n, err := q.CountInvites(ctx, user)
		if err != nil {
			return err
		}
		if n >= maxInvites {
			return auth.Conflict
		}
		i, err := q.AddInvite(ctx, db.AddInviteParams{UserID: user, Code: strings.ToLower(rand.Text()[:12]), FirstBps: s.opts.FirstBps, RenewBps: s.opts.RenewBps})
		out = Invite{i.ID, i.Code, i.FirstBps, i.RenewBps, 0}
		return err
	})
	return out, err
}

func (s *Service) Invites(ctx context.Context, user ID) ([]Invite, error) {
	rows, err := s.q.UserInvites(ctx, user)
	out := make([]Invite, 0, len(rows))
	for _, r := range rows {
		out = append(out, Invite{r.ID, r.Code, r.FirstBps, r.RenewBps, r.Referrals})
	}
	return out, err
}

func (s *Service) SetRates(ctx context.Context, a auth.Actor, proof auth.Approval, id ID, first, renew int32) error {
	if first < 0 || first > 10000 || renew < 0 || renew > 10000 {
		return auth.Invalid
	}
	return s.admin.Manage(ctx, a, proof, "affiliate.manage", "invite.rates", func(q *db.Queries) (string, error) {
		n, err := q.SetInviteRates(ctx, db.SetInviteRatesParams{ID: id, FirstBps: first, RenewBps: renew})
		if err == nil && n == 0 {
			err = auth.NotFound
		}
		return id.String(), err
	})
}

// share 按基点向下取整计算佣金。
func share(amount int64, bps int32) int64 {
	n := new(big.Int).Mul(big.NewInt(amount), big.NewInt(int64(bps)))
	return n.Quo(n, big.NewInt(10000)).Int64()
}

// Accrue 在订单完成的同一事务内为邀请人冻结佣金。调用方须已锁定订单。
func (s *Service) Accrue(ctx context.Context, q *db.Queries, order ID) error {
	o, err := q.LockIntent(ctx, order)
	if err != nil {
		return err
	}
	if o.State != "completed" || o.Kind == "deposit" || o.Amount <= 0 {
		return nil
	}
	ref, err := q.ReferralFor(ctx, o.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	prior, err := q.PriorCommission(ctx, ref.ID)
	if err != nil {
		return err
	}
	rate := ref.FirstBps
	if prior {
		rate = ref.RenewBps
	}
	amount := share(o.Amount, rate)
	if amount <= 0 {
		return nil
	}
	id, err := q.AddCommission(ctx, db.AddCommissionParams{ReferralID: ref.ID, OrderID: o.ID, RateBps: rate, Amount: amount, HoldHours: s.opts.HoldHours})
	if err != nil {
		return err
	}
	_, err = ledger.Post(ctx, q, ledger.Posting{Key: "commission:" + id.String(), Currency: o.Currency, Reason: "commission", Order: o.ID,
		Lines: []ledger.Line{{User: ref.InviterID, Kind: "frozen", Amount: amount}, {Kind: "expense", Amount: -amount}}})
	return err
}

// Reverse 在退款事务内冲正订单佣金。已结算佣金从邀请人佣金余额扣回，余额不足返回冲突。
func (s *Service) Reverse(ctx context.Context, q *db.Queries, order ID) error {
	c, err := q.LockOrderCommission(ctx, order)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if c.State == "reversed" {
		return nil
	}
	original, err := q.PostingByKey(ctx, "commission:"+c.ID.String())
	if err != nil {
		return err
	}
	from := "frozen"
	if c.State == "settled" {
		from = "commission"
	}
	if _, err = ledger.Post(ctx, q, ledger.Posting{Key: "commission-reverse:" + c.ID.String(), Currency: c.Currency, Reason: "commission_reverse", Order: order, Reversal: original,
		Lines: []ledger.Line{{User: c.InviterID, Kind: from, Amount: -c.Amount}, {Kind: "expense", Amount: c.Amount}}}); err != nil {
		return err
	}
	return q.SetCommissionState(ctx, db.SetCommissionStateParams{ID: c.ID, State: "reversed"})
}

// Sweep 把冻结期已满的佣金转入邀请人佣金余额，每批最多 100 条，跳过被其他事务锁定的记录。
func (s *Service) Sweep(ctx context.Context) error {
	return s.tx(ctx, func(q *db.Queries) error {
		due, err := q.DueCommissions(ctx)
		if err != nil {
			return err
		}
		for _, c := range due {
			if _, err = ledger.Post(ctx, q, ledger.Posting{Key: "commission-settle:" + c.ID.String(), Currency: c.Currency, Reason: "commission_settle",
				Lines: []ledger.Line{{User: c.InviterID, Kind: "frozen", Amount: -c.Amount}, {User: c.InviterID, Kind: "commission", Amount: c.Amount}}}); err != nil {
				return err
			}
			if err = q.SetCommissionState(ctx, db.SetCommissionStateParams{ID: c.ID, State: "settled"}); err != nil {
				return err
			}
		}
		return nil
	})
}

type Commission struct {
	db.UserCommissionsRow
	Amount int64 `json:"amount,string"`
}

func (s *Service) Commissions(ctx context.Context, user, cursor ID) ([]Commission, error) {
	rows, err := s.q.UserCommissions(ctx, db.UserCommissionsParams{InviterID: user, CursorID: cursor})
	out := make([]Commission, 0, len(rows))
	for _, r := range rows {
		out = append(out, Commission{r, r.Amount})
	}
	return out, err
}

type Balance struct {
	Currency   string `json:"currency"`
	Commission int64  `json:"commission,string"`
	Frozen     int64  `json:"frozen,string"`
}

// Summary 是推广账户概况。Withdrawal 表示当前是否允许佣金提现。
type Summary struct {
	Withdrawal bool      `json:"withdrawal"`
	Balances   []Balance `json:"balances"`
}

// Balances 返回佣金余额与冻结金额。冻结金额包含未到期佣金和待处理提现。
func (s *Service) Balances(ctx context.Context, user ID) (Summary, error) {
	allowed, err := withdrawable(ctx, s.q)
	if err != nil {
		return Summary{}, err
	}
	rows, err := s.q.AffiliateBalances(ctx, user)
	out := Summary{allowed, []Balance{}}
	for _, r := range rows {
		if len(out.Balances) == 0 || out.Balances[len(out.Balances)-1].Currency != r.Currency {
			out.Balances = append(out.Balances, Balance{Currency: r.Currency})
		}
		b := &out.Balances[len(out.Balances)-1]
		if r.Kind == "commission" {
			b.Commission = r.Balance
		} else {
			b.Frozen = r.Balance
		}
	}
	return out, err
}
