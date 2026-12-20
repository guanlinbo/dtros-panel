// Package report 提供管理统计、趋势、导出与监控快照。财务口径以账本为准，见决策 0009。
package report

import (
	"context"
	"errors"
	"regexp"
	"time"
	_ "time/tzdata" // 镜像不含系统时区库，内嵌 IANA 数据保证时区换算可用。

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

type ID = auth.ID

const (
	permission = "reports.read"
	maxDays    = 366
	defaultDay = 30
)

var (
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	zonePattern     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+\-]*(/[A-Za-z0-9_+\-]+){0,2}$`)
)

type Service struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	admin *auth.Service
	now   func() time.Time
}

func New(pool *pgxpool.Pool, admin *auth.Service) *Service {
	return &Service{pool, db.New(pool), admin, time.Now}
}

// Range 是管理员给定的日期区间。From 与 To 为时区内的日期且均包含在内，缺省为截至今天的 30 天。
type Range struct {
	Zone string
	From string
	To   string
}

type window struct {
	zone         string
	since, until pgtype.Timestamptz
}

func (s *Service) window(ctx context.Context, r Range) (window, error) {
	var w window
	if r.Zone == "" {
		r.Zone = "UTC"
	}
	if !zonePattern.MatchString(r.Zone) || len(r.Zone) > 64 {
		return w, auth.Invalid
	}
	loc, err := time.LoadLocation(r.Zone)
	if err != nil {
		return w, auth.Invalid
	}
	// 数据库与 Go 的时区库版本可能不同，两边都认可才使用。
	if ok, err := s.q.KnownZone(ctx, r.Zone); err != nil {
		return w, err
	} else if !ok {
		return w, auth.Invalid
	}
	today := s.now().In(loc)
	to := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	if r.To != "" {
		if to, err = time.ParseInLocation(time.DateOnly, r.To, loc); err != nil {
			return w, auth.Invalid
		}
	}
	from := to.AddDate(0, 0, 1-defaultDay)
	if r.From != "" {
		if from, err = time.ParseInLocation(time.DateOnly, r.From, loc); err != nil {
			return w, auth.Invalid
		}
	}
	end := to.AddDate(0, 0, 1)
	if !from.Before(end) || from.AddDate(0, 0, maxDays).Before(end) {
		return w, auth.Invalid
	}
	return window{r.Zone, stamp(from), stamp(end)}, nil
}

func stamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func currency(c string) error {
	if c != "" && !currencyPattern.MatchString(c) {
		return auth.Invalid
	}
	return nil
}

func (s *Service) check(ctx context.Context, a auth.Actor) error {
	return s.admin.Check(ctx, a, permission)
}

// zoneError 把数据库拒绝的时区参数映射为请求错误。
func zoneError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "22023" {
		return auth.Invalid
	}
	return err
}

type FinanceDay struct {
	Day        string `json:"day"`
	Currency   string `json:"currency"`
	Gross      int64  `json:"gross,string"`
	Refunds    int64  `json:"refunds,string"`
	Net        int64  `json:"net,string"`
	PaidOrders int64  `json:"paid_orders"`
	Deposits   int64  `json:"deposits,string"`
	Commission int64  `json:"commission,string"`
	Payouts    int64  `json:"payouts,string"`
}

type Finance struct {
	Zone   string       `json:"zone"`
	Since  time.Time    `json:"since"`
	Until  time.Time    `json:"until"`
	Days   []FinanceDay `json:"days"`
	Totals []FinanceDay `json:"totals"`
}

// Finance 返回区间内按日、按币种的账本汇总，Totals 每个币种一行，Day 为空。
func (s *Service) Finance(ctx context.Context, a auth.Actor, r Range, cur string) (Finance, error) {
	var out Finance
	if err := s.check(ctx, a); err != nil {
		return out, err
	}
	if err := currency(cur); err != nil {
		return out, err
	}
	w, err := s.window(ctx, r)
	if err != nil {
		return out, err
	}
	rows, err := s.q.FinanceDaily(ctx, db.FinanceDailyParams{Zone: w.zone, Since: w.since, Until: w.until, FilterCurrency: cur})
	if err != nil {
		return out, zoneError(err)
	}
	out = Finance{Zone: w.zone, Since: w.since.Time, Until: w.until.Time, Days: make([]FinanceDay, 0, len(rows)), Totals: []FinanceDay{}}
	index := map[string]int{}
	for _, row := range rows {
		d := FinanceDay{row.Day, row.Currency, row.Gross, row.Refunds, row.Gross - row.Refunds, row.PaidOrders, row.Deposits, row.Commission, row.Payouts}
		out.Days = append(out.Days, d)
		i, ok := index[d.Currency]
		if !ok {
			i = len(out.Totals)
			index[d.Currency] = i
			out.Totals = append(out.Totals, FinanceDay{Currency: d.Currency})
		}
		t := &out.Totals[i]
		t.Gross += d.Gross
		t.Refunds += d.Refunds
		t.Net += d.Net
		t.PaidOrders += d.PaidOrders
		t.Deposits += d.Deposits
		t.Commission += d.Commission
		t.Payouts += d.Payouts
	}
	return out, nil
}

type ActivityDay struct {
	Day          string `json:"day"`
	NewUsers     int64  `json:"new_users"`
	PaidOrders   int64  `json:"paid_orders"`
	Trials       int64  `json:"trials"`
	Tickets      int64  `json:"tickets"`
	ChargedBytes int64  `json:"charged_bytes,string"`
}

// Activity 返回区间内每天的运营数据，没有数据的日期补 0。
func (s *Service) Activity(ctx context.Context, a auth.Actor, r Range) ([]ActivityDay, error) {
	if err := s.check(ctx, a); err != nil {
		return nil, err
	}
	w, err := s.window(ctx, r)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ActivityDaily(ctx, db.ActivityDailyParams{Zone: w.zone, Since: w.since, Until: w.until})
	out := make([]ActivityDay, 0, len(rows))
	for _, row := range rows {
		out = append(out, ActivityDay(row))
	}
	return out, zoneError(err)
}

type CurrencyTotals struct {
	Currency   string `json:"currency"`
	Wallet     int64  `json:"wallet,string"`
	Frozen     int64  `json:"frozen,string"`
	Commission int64  `json:"commission,string"`
	Revenue    int64  `json:"revenue,string"`
	Expense    int64  `json:"expense,string"`
	Clearing   int64  `json:"clearing,string"`
	// Balanced 表示该币种全部分录合计为 0。
	Balanced bool `json:"balanced"`
}

type Withdrawals struct {
	Currency string `json:"currency"`
	Count    int64  `json:"count"`
	Amount   int64  `json:"amount,string"`
}

type Overview struct {
	ObservedAt          time.Time               `json:"observed_at"`
	Users               map[string]int64        `json:"users"`
	ActiveSubscriptions int64                   `json:"active_subscriptions"`
	Currencies          []CurrencyTotals        `json:"currencies"`
	Withdrawals         []Withdrawals           `json:"withdrawals"`
	Operations          db.OperationalCountsRow `json:"operations"`
	Queue               map[string]int64        `json:"queue"`
}

// Overview 返回当前时刻的平台快照，在同一个只读可重复读事务内读取，各项数据彼此一致。
func (s *Service) Overview(ctx context.Context, a auth.Actor) (Overview, error) {
	out := Overview{Users: map[string]int64{}, Queue: map[string]int64{}, Currencies: []CurrencyTotals{}, Withdrawals: []Withdrawals{}}
	if err := s.check(ctx, a); err != nil {
		return out, err
	}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		out.ObservedAt = s.now().UTC()
		users, err := q.UserCounts(ctx)
		if err != nil {
			return err
		}
		for _, u := range users {
			out.Users[u.Status] = u.N
		}
		if out.ActiveSubscriptions, err = q.ActiveSubscriptions(ctx); err != nil {
			return err
		}
		totals, err := q.AccountTotals(ctx)
		if err != nil {
			return err
		}
		out.Currencies = currencies(totals)
		pending, err := q.PendingWithdrawals(ctx)
		if err != nil {
			return err
		}
		for _, p := range pending {
			out.Withdrawals = append(out.Withdrawals, Withdrawals{p.Currency, p.N, p.Amount})
		}
		if out.Operations, err = q.OperationalCounts(ctx); err != nil {
			return err
		}
		queue, err := q.QueueCounts(ctx)
		for _, j := range queue {
			out.Queue[j.State] = j.Jobs
		}
		return err
	})
	return out, err
}

func currencies(rows []db.AccountTotalsRow) []CurrencyTotals {
	out := []CurrencyTotals{}
	sum := map[string]int64{}
	index := map[string]int{}
	for _, r := range rows {
		i, ok := index[r.Currency]
		if !ok {
			i = len(out)
			index[r.Currency] = i
			out = append(out, CurrencyTotals{Currency: r.Currency})
		}
		c := &out[i]
		sum[r.Currency] += r.Balance
		switch {
		case !r.System && r.Kind == "available":
			c.Wallet += r.Balance
		case !r.System && r.Kind == "frozen":
			c.Frozen += r.Balance
		case !r.System && r.Kind == "commission":
			c.Commission += r.Balance
		case r.System && r.Kind == "revenue":
			c.Revenue += r.Balance
		case r.System && r.Kind == "expense":
			c.Expense += r.Balance
		case r.System && r.Kind == "clearing":
			c.Clearing += r.Balance
		}
	}
	for i := range out {
		out[i].Balanced = sum[out[i].Currency] == 0
	}
	return out
}

type CouponUsage struct {
	ID       ID     `json:"id"`
	Code     string `json:"code"`
	Currency string `json:"currency"`
	Used     int64  `json:"used"`
	Discount int64  `json:"discount,string"`
}

type CommissionTotals struct {
	Currency string `json:"currency"`
	State    string `json:"state"`
	Count    int64  `json:"count"`
	Amount   int64  `json:"amount,string"`
}

type Promotion struct {
	Zone        string             `json:"zone"`
	Since       time.Time          `json:"since"`
	Until       time.Time          `json:"until"`
	Referrals   int64              `json:"referrals"`
	Coupons     []CouponUsage      `json:"coupons"`
	Commissions []CommissionTotals `json:"commissions"`
}

// Promotion 汇总区间内的券使用、新增邀请和佣金。券按使用次数取前 100 个。
func (s *Service) Promotion(ctx context.Context, a auth.Actor, r Range) (Promotion, error) {
	var out Promotion
	if err := s.check(ctx, a); err != nil {
		return out, err
	}
	w, err := s.window(ctx, r)
	if err != nil {
		return out, err
	}
	out = Promotion{Zone: w.zone, Since: w.since.Time, Until: w.until.Time, Coupons: []CouponUsage{}, Commissions: []CommissionTotals{}}
	coupons, err := s.q.CouponReport(ctx, db.CouponReportParams{Since: w.since, Until: w.until})
	if err != nil {
		return out, err
	}
	for _, c := range coupons {
		out.Coupons = append(out.Coupons, CouponUsage(c))
	}
	commissions, err := s.q.CommissionReport(ctx, db.CommissionReportParams{Since: w.since, Until: w.until})
	if err != nil {
		return out, err
	}
	for _, c := range commissions {
		out.Commissions = append(out.Commissions, CommissionTotals{c.Currency, c.State, c.N, c.Amount})
	}
	out.Referrals, err = s.q.NewReferrals(ctx, db.NewReferralsParams{Since: w.since, Until: w.until})
	return out, err
}

// Snapshot 供监控采集，不检查管理员权限，只返回计数。
type Snapshot struct {
	Operations db.OperationalCountsRow
	Queue      map[string]int64
}

func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	out := Snapshot{Queue: map[string]int64{}}
	var err error
	if out.Operations, err = s.q.OperationalCounts(ctx); err != nil {
		return out, err
	}
	queue, err := s.q.QueueCounts(ctx)
	for _, j := range queue {
		out.Queue[j.State] = j.Jobs
	}
	return out, err
}
