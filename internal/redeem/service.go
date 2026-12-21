// Package redeem 实现兑换码：管理员批量生成，用户兑换为钱包余额、订阅时长或叠加流量。见决策 0017。
package redeem

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/ledger"
	"dtros.panel/backend/internal/subscription"
)

type ID = auth.ID

const (
	// MaxCodes 是单批生成上限，限制单次请求的事务大小与明文暴露面。
	MaxCodes = 1000
	// codeLength 个 Base32 字符，约 100 位随机熵，因此摘要使用不带密钥的 SHA-256。
	codeLength = 20
	// Permission 是兑换码管理权限。
	Permission = "redeem.manage"
)

// Refusal 是可向用户说明原因的兑换失败，按冲突（409）处理，Reason 作为错误码返回。
type Refusal string

const (
	Expired    Refusal = "code_expired"
	Exhausted  Refusal = "code_exhausted"
	Used       Refusal = "code_already_redeemed"
	Disabled   Refusal = "code_disabled"
	Ineligible Refusal = "subscription_ineligible"
)

func (r Refusal) Error() string        { return string(r) }
func (r Refusal) Reason() string       { return string(r) }
func (r Refusal) Is(target error) bool { return target == auth.Conflict }
func digest(code string) []byte        { d := sha256.Sum256([]byte(code)); return d[:] }
func hint(code string) string          { return code[len(code)-4:] }
func valid(kind string) bool           { return kind == "balance" || kind == "days" || kind == "traffic" }
func currency(c string) bool {
	return len(c) == 3 && strings.Trim(c, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
}

// Normalize 去掉空白与连字符并转为大写；不是 20 位 Base32 字符时返回 false。
func Normalize(raw string) (string, bool) {
	c := strings.ToUpper(strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, raw))
	if len(c) != codeLength {
		return "", false
	}
	for _, r := range c {
		if (r < 'A' || r > 'Z') && (r < '2' || r > '7') {
			return "", false
		}
	}
	return c, true
}

// format 以 5 位一组显示，便于抄写。
func format(c string) string {
	return c[0:5] + "-" + c[5:10] + "-" + c[10:15] + "-" + c[15:20]
}

func generate() (string, error) {
	b := make([]byte, 13)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.EncodeToString(b)[:codeLength], nil
}

type Service struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	admin *auth.Service
}

func New(pool *pgxpool.Pool, admin *auth.Service) *Service {
	return &Service{pool, db.New(pool), admin}
}

// NewBatch 描述一批兑换码。Amount 的单位随 Kind：balance 为币种最小单位，days 为天，traffic 为 Byte。
type NewBatch struct {
	Name     string             `json:"name"`
	Kind     string             `json:"kind"`
	Amount   int64              `json:"amount,string"`
	Currency string             `json:"currency,omitempty"`
	PlanID   ID                 `json:"plan_id"`
	Count    int32              `json:"count"`
	MaxUses  int32              `json:"max_uses"`
	StartsAt pgtype.Timestamptz `json:"starts_at"`
	EndsAt   pgtype.Timestamptz `json:"ends_at"`
}

func (n NewBatch) valid() bool {
	name := strings.TrimSpace(n.Name)
	if name == "" || len(n.Name) > 80 || strings.ContainsRune(n.Name, 0) || !valid(n.Kind) || n.Amount <= 0 || n.Count < 1 || n.Count > MaxCodes ||
		n.MaxUses < 1 || n.MaxUses > 100000 || !n.StartsAt.Valid || !n.EndsAt.Valid || !n.StartsAt.Time.Before(n.EndsAt.Time) {
		return false
	}
	if n.Kind == "balance" {
		return currency(n.Currency) && !n.PlanID.Valid
	}
	return n.Currency == "" && (n.Kind != "days" || n.Amount <= 3650)
}

// Generated 返回批次 ID 与明文兑换码。明文只在此处出现一次，库内只存摘要。
type Generated struct {
	BatchID ID       `json:"batch_id"`
	Codes   []string `json:"codes"`
}

func (s *Service) Generate(ctx context.Context, a auth.Actor, proof auth.Approval, n NewBatch) (Generated, error) {
	var out Generated
	if !n.valid() {
		return out, auth.Invalid
	}
	var cur pgtype.Text
	if n.Kind == "balance" {
		cur = pgtype.Text{String: n.Currency, Valid: true}
	}
	codes := make([]string, 0, n.Count)
	for range n.Count {
		c, err := generate()
		if err != nil {
			return out, err
		}
		codes = append(codes, c)
	}
	err := s.admin.Manage(ctx, a, proof, Permission, "redeem.generate", func(q *db.Queries) (string, error) {
		if n.PlanID.Valid {
			if _, err := q.LockPlan(ctx, n.PlanID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return "", auth.NotFound
				}
				return "", err
			}
		}
		id, err := q.AddRedeemBatch(ctx, db.AddRedeemBatchParams{AdminID: a.ID, Name: strings.TrimSpace(n.Name), Kind: n.Kind, Amount: n.Amount,
			Currency: cur, PlanID: n.PlanID, CodeCount: n.Count, MaxUses: n.MaxUses, StartsAt: n.StartsAt, EndsAt: n.EndsAt})
		if err != nil {
			return "", err
		}
		for _, c := range codes {
			if err = q.AddRedeemCode(ctx, db.AddRedeemCodeParams{BatchID: id, Digest: digest(c), Hint: hint(c)}); err != nil {
				return "", err
			}
		}
		out.BatchID = id
		return id.String(), nil
	})
	if err != nil {
		return Generated{}, err
	}
	for _, c := range codes {
		out.Codes = append(out.Codes, format(c))
	}
	return out, nil
}

// Batch 是管理端批次列表项，不含任何兑换码明文。
type Batch struct {
	ID         ID                 `json:"id"`
	CreatedAt  pgtype.Timestamptz `json:"created_at"`
	Name       string             `json:"name"`
	Kind       string             `json:"kind"`
	Amount     int64              `json:"amount,string"`
	Currency   *string            `json:"currency"`
	PlanID     ID                 `json:"plan_id"`
	Count      int32              `json:"count"`
	MaxUses    int32              `json:"max_uses"`
	StartsAt   pgtype.Timestamptz `json:"starts_at"`
	EndsAt     pgtype.Timestamptz `json:"ends_at"`
	DisabledAt pgtype.Timestamptz `json:"disabled_at"`
	Redeemed   int64              `json:"redeemed"`
}

func (s *Service) Batches(ctx context.Context, a auth.Actor, cursor ID) ([]Batch, error) {
	if err := s.admin.Check(ctx, a, Permission); err != nil {
		return nil, err
	}
	rows, err := s.q.RedeemBatches(ctx, cursor)
	out := make([]Batch, 0, len(rows))
	for _, r := range rows {
		b := Batch{r.ID, r.CreatedAt, r.Name, r.Kind, r.Amount, nil, r.PlanID, r.CodeCount, r.MaxUses, r.StartsAt, r.EndsAt, r.DisabledAt, r.Redeemed}
		if r.Currency.Valid {
			c := r.Currency.String
			b.Currency = &c
		}
		out = append(out, b)
	}
	return out, err
}

// CodeView 是批次内单个兑换码的使用情况，只含末 4 位。
type CodeView struct {
	ID   ID     `json:"id"`
	Hint string `json:"hint"`
	Uses int32  `json:"uses"`
}

func (s *Service) Codes(ctx context.Context, a auth.Actor, batch ID) ([]CodeView, error) {
	if err := s.admin.Check(ctx, a, Permission); err != nil {
		return nil, err
	}
	rows, err := s.q.RedeemBatchCodes(ctx, batch)
	out := make([]CodeView, 0, len(rows))
	for _, r := range rows {
		out = append(out, CodeView{r.ID, r.Hint, r.Uses})
	}
	return out, err
}

func (s *Service) Disable(ctx context.Context, a auth.Actor, proof auth.Approval, batch ID) error {
	return s.admin.Manage(ctx, a, proof, Permission, "redeem.disable", func(q *db.Queries) (string, error) {
		n, err := q.DisableRedeemBatch(ctx, batch)
		if err == nil && n == 0 {
			err = auth.NotFound
		}
		return batch.String(), err
	})
}

// Result 是兑换结果。
type Result struct {
	Kind           string  `json:"kind"`
	Amount         int64   `json:"amount,string"`
	Currency       *string `json:"currency"`
	SubscriptionID ID      `json:"subscription_id"`
}

// Redeem 兑换一个码。锁定码行串行化并发兑换；同一用户同一码只能兑换一次，总次数受 max_uses 限制。
// 余额写入不可变账本（对手方为平台费用科目），时长与流量写入用户指定的本人订阅并记订阅事件，全部在同一事务内。
func (s *Service) Redeem(ctx context.Context, user ID, raw string, subscriptionID ID) (Result, error) {
	var out Result
	code, ok := Normalize(raw)
	if !ok {
		return out, auth.Invalid
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		u, err := q.LockUser(ctx, user)
		if err != nil {
			return auth.NotFound
		}
		if u.Status != "active" || !u.VerifiedAt.Valid {
			return auth.Forbidden
		}
		c, err := q.LockRedeemCode(ctx, digest(code))
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.NotFound
		}
		if err != nil {
			return err
		}
		now, err := q.DBTime(ctx)
		if err != nil {
			return err
		}
		switch {
		case c.DisabledAt.Valid:
			return Disabled
		case now.Time.Before(c.StartsAt.Time) || !now.Time.Before(c.EndsAt.Time):
			return Expired
		case c.Uses >= c.MaxUses:
			return Exhausted
		}
		if done, err := q.Redeemed(ctx, db.RedeemedParams{CodeID: c.ID, UserID: user}); err != nil || done {
			if err == nil {
				err = Used
			}
			return err
		}
		out = Result{Kind: c.Kind, Amount: c.Amount}
		var posting ID
		if c.Kind == "balance" {
			if subscriptionID.Valid {
				return auth.Invalid
			}
			cur := c.Currency.String
			out.Currency = &cur
			posting, err = ledger.Post(ctx, q, ledger.Posting{Key: "redeem:" + c.ID.String() + ":" + user.String(), Currency: cur, Reason: "redeem",
				Lines: []ledger.Line{{User: user, Kind: "available", Amount: c.Amount}, {Kind: "expense", Amount: -c.Amount}}})
			if err != nil {
				return err
			}
		} else {
			if !subscriptionID.Valid {
				return auth.Invalid
			}
			if err = subscription.Grant(ctx, q, user, subscriptionID, c.Kind, c.Amount, c.PlanID); err != nil {
				if errors.Is(err, auth.Conflict) {
					return Ineligible
				}
				return err
			}
			out.SubscriptionID = subscriptionID
		}
		if err = q.UseRedeemCode(ctx, c.ID); err != nil {
			return err
		}
		return q.AddRedemption(ctx, db.AddRedemptionParams{CodeID: c.ID, UserID: user, SubscriptionID: subscriptionID, TransactionID: posting})
	})
	return out, err
}
