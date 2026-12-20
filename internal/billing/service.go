package billing

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

type ID = auth.ID

type Options struct {
	// Secrets 以渠道 secret_ref 为键保存回调验签密钥，由进程入口从配置解析后注入。
	Secrets map[string][]byte
	// Now 仅用于校验回调时间戳，测试可替换。默认使用系统时钟。
	Now func() time.Time
	// Rewards 在订单完成与退款的同一事务内处理返佣，可为空。
	Rewards Rewards
}

// Rewards 是推广领域提供给支付流程的窄接口。
type Rewards interface {
	Accrue(ctx context.Context, q *db.Queries, order ID) error
	Reverse(ctx context.Context, q *db.Queries, order ID) error
}

type Service struct {
	pool    *pgxpool.Pool
	q       *db.Queries
	admin   *auth.Service
	secrets map[string][]byte
	now     func() time.Time
	rewards Rewards
}

func New(pool *pgxpool.Pool, admin *auth.Service, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{pool, db.New(pool), admin, o.Secrets, o.Now, o.Rewards}
}

func (s *Service) accrue(ctx context.Context, q *db.Queries, order ID) error {
	if s.rewards == nil {
		return nil
	}
	return s.rewards.Accrue(ctx, q, order)
}

// ParseSecrets 解析 ref=十六进制 的逗号分隔列表。每个密钥至少 32 字节，引用名不可重复。
func ParseSecrets(raw string) (map[string][]byte, error) {
	out := make(map[string][]byte)
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	for item := range strings.SplitSeq(raw, ",") {
		ref, value, ok := strings.Cut(strings.TrimSpace(item), "=")
		key, err := hex.DecodeString(value)
		if !ok || !validRef(ref) || err != nil || len(key) < 32 || out[ref] != nil {
			return nil, errors.New("invalid payment secrets")
		}
		out[ref] = key
	}
	return out, nil
}

func validRef(s string) bool {
	return len(s) > 0 && len(s) <= 64 && strings.IndexFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-'
	}) < 0
}

func (s *Service) tx(ctx context.Context, fn func(pgx.Tx, *db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(tx, s.q.WithTx(tx)) })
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

func record(ctx context.Context, q *db.Queries, order ID, state, reason string) error {
	return q.RecordIntent(ctx, db.RecordIntentParams{OrderID: order, State: state, Reason: reason})
}

func transition(ctx context.Context, q *db.Queries, order ID, state, reason string) error {
	if err := q.SetOrderState(ctx, db.SetOrderStateParams{ID: order, State: state}); err != nil {
		return err
	}
	return record(ctx, q, order, state, reason)
}
