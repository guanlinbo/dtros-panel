package nodes

import (
	"context"
	"errors"
	"math"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/subscription"
)

const (
	maxBatch   = 200
	futureSkew = 5 * time.Minute
	maxAge     = 31 * 24 * time.Hour
)

// Report 是节点对某订阅在一个计数世代内的累计计数。
type Report struct {
	SubscriptionID ID                 `json:"subscription_id"`
	Epoch          ID                 `json:"epoch"`
	Sequence       int64              `json:"sequence"`
	MeasuredAt     pgtype.Timestamptz `json:"measured_at"`
	UploadTotal    int64              `json:"upload_total,string"`
	DownloadTotal  int64              `json:"download_total,string"`
}

// Outcome 逐条说明处理结果：settled 已结算，buffered 等待缺口补报，duplicate 重复，anomaly 计数回退或无对应周期，rejected 被拒。
type Outcome struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// charge 计算计费字节：上下行之和乘倍率基点后向下取整，超过 BIGINT 时饱和。
func charge(up, down, multiplier int64) int64 {
	n := new(big.Int).Add(big.NewInt(up), big.NewInt(down))
	n.Mul(n, big.NewInt(multiplier))
	n.Quo(n, big.NewInt(10000))
	if !n.IsInt64() {
		return math.MaxInt64
	}
	return n.Int64()
}

func (s *Service) valid(r Report, now time.Time) bool {
	m := r.MeasuredAt.Time
	return r.SubscriptionID.Valid && r.Epoch.Valid && r.MeasuredAt.Valid && r.Sequence >= 0 && r.UploadTotal >= 0 && r.DownloadTotal >= 0 &&
		!m.After(now.Add(futureSkew)) && !m.Before(now.Add(-maxAge))
}

// Traffic 处理一批上报。每条在独立事务中按订阅加锁写入并尝试结算，单条失败不影响其他条目。
func (s *Service) Traffic(ctx context.Context, n db.Node, reports []Report) ([]Outcome, error) {
	if len(reports) == 0 || len(reports) > maxBatch {
		return nil, auth.Invalid
	}
	out := make([]Outcome, len(reports))
	now := s.now()
	for i, r := range reports {
		// 数据库只保存到微秒，先截断以便重报比较一致。
		r.MeasuredAt.Time = r.MeasuredAt.Time.Truncate(time.Microsecond)
		if !s.valid(r, now) {
			out[i] = Outcome{"rejected", "invalid"}
			continue
		}
		err := s.tx(ctx, func(q *db.Queries) error {
			var err error
			out[i], err = s.ingest(ctx, q, n, r)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) ingest(ctx context.Context, q *db.Queries, n db.Node, r Report) (Outcome, error) {
	if _, err := q.LockServedSubscription(ctx, db.LockServedSubscriptionParams{ID: r.SubscriptionID, NodeID: n.ID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Outcome{"rejected", "not_served"}, nil
		}
		return Outcome{}, err
	}
	key := db.FindReportParams{NodeID: n.ID, SubscriptionID: r.SubscriptionID, Epoch: r.Epoch, Sequence: r.Sequence}
	_, err := q.AddReport(ctx, db.AddReportParams{NodeID: n.ID, SubscriptionID: r.SubscriptionID, Epoch: r.Epoch, Sequence: r.Sequence,
		MeasuredAt: r.MeasuredAt, UploadTotal: r.UploadTotal, DownloadTotal: r.DownloadTotal})
	if errors.Is(err, pgx.ErrNoRows) {
		prior, err := q.FindReport(ctx, key)
		if err != nil {
			return Outcome{}, err
		}
		if prior.UploadTotal != r.UploadTotal || prior.DownloadTotal != r.DownloadTotal || !prior.MeasuredAt.Time.Equal(r.MeasuredAt.Time) {
			return Outcome{"rejected", "conflict"}, nil
		}
		return Outcome{"duplicate", ""}, nil
	}
	if err != nil {
		return Outcome{}, err
	}
	if err = s.settle(ctx, q, n, r.SubscriptionID, r.Epoch); err != nil {
		return Outcome{}, err
	}
	mine, err := q.FindReport(ctx, key)
	switch {
	case err != nil:
		return Outcome{}, err
	case mine.Anomaly:
		return Outcome{"anomaly", ""}, nil
	case mine.SettledAt.Valid:
		return Outcome{"settled", ""}, nil
	}
	return Outcome{"buffered", ""}, nil
}

// settle 从已结算序号起依次处理连续报告，遇到缺口停止。
func (s *Service) settle(ctx context.Context, q *db.Queries, n db.Node, sub, epoch ID) error {
	head, err := q.SettledHead(ctx, db.SettledHeadParams{NodeID: n.ID, SubscriptionID: sub, Epoch: epoch})
	if err != nil {
		return err
	}
	var up, down int64
	base, err := q.Baseline(ctx, db.BaselineParams{NodeID: n.ID, SubscriptionID: sub, Epoch: epoch})
	if err == nil {
		up, down = base.UploadTotal, base.DownloadTotal
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	pending, err := q.PendingReports(ctx, db.PendingReportsParams{NodeID: n.ID, SubscriptionID: sub, Epoch: epoch})
	if err != nil {
		return err
	}
	for _, r := range pending {
		if r.Sequence < head {
			// 已被更大序号覆盖的迟到报告不再计费。
			if err = q.SettleReport(ctx, db.SettleReportParams{ID: r.ID, Anomaly: true}); err != nil {
				return err
			}
			continue
		}
		if r.Sequence != head+1 {
			return nil
		}
		head = r.Sequence
		if r.UploadTotal < up || r.DownloadTotal < down {
			if err = q.SettleReport(ctx, db.SettleReportParams{ID: r.ID, Anomaly: true}); err != nil {
				return err
			}
			continue
		}
		dUp, dDown := r.UploadTotal-up, r.DownloadTotal-down
		period, err := subscription.PeriodFor(ctx, q, sub, r.MeasuredAt.Time)
		if errors.Is(err, auth.NotFound) {
			if err = q.SettleReport(ctx, db.SettleReportParams{ID: r.ID, Anomaly: true}); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		charged := charge(dUp, dDown, n.MultiplierBps)
		if err = q.AddUsage(ctx, db.AddUsageParams{ReportID: r.ID, SubscriptionID: sub, PeriodID: period.ID, MeasuredAt: r.MeasuredAt,
			UploadBytes: dUp, DownloadBytes: dDown, MultiplierBps: n.MultiplierBps, ChargedBytes: charged}); err != nil {
			return err
		}
		if err = q.ChargePeriod(ctx, db.ChargePeriodParams{ID: period.ID, Charged: charged}); err != nil {
			return err
		}
		if err = q.AddRollup(ctx, db.AddRollupParams{SubscriptionID: sub, NodeID: n.ID, At: r.MeasuredAt, UploadBytes: dUp, DownloadBytes: dDown, ChargedBytes: charged}); err != nil {
			return err
		}
		if err = q.SettleReport(ctx, db.SettleReportParams{ID: r.ID, Anomaly: false}); err != nil {
			return err
		}
		up, down = r.UploadTotal, r.DownloadTotal
	}
	return nil
}
