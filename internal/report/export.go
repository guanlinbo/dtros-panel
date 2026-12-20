package report

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

const exportLimit = 5000

// Table 是一页导出结果。Next 非空时表示还有下一页，以其作为 cursor 继续读取。
type Table struct {
	Name   string
	Header []string
	Rows   [][]string
	Next   ID
}

// Filter 与对应列表的过滤条件一致。
type Filter struct {
	Range
	State    string
	Currency string
	Cursor   ID
	Limit    int
}

// cell 防止表格软件把文本当作公式执行。只用于文本列，数值列保持原样。
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func when(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339Nano)
}

func num(n int64) string { return strconv.FormatInt(n, 10) }

func (f Filter) limit() (int32, error) {
	switch {
	case f.Limit == 0:
		return exportLimit, nil
	case f.Limit < 1 || f.Limit > exportLimit:
		return 0, auth.Invalid
	}
	return int32(f.Limit), nil
}

var (
	orderStates      = map[string]bool{"": true, "pending": true, "paying": true, "paid": true, "fulfilling": true, "completed": true, "cancelled": true, "expired": true, "refunding": true, "refunded": true, "failed": true}
	commissionStates = map[string]bool{"": true, "frozen": true, "settled": true, "reversed": true}
)

// export 在审计事务内读取，导出与审计记录同时成功或同时失败。
func (s *Service) export(ctx context.Context, a auth.Actor, request, name string, read func(*db.Queries) error) error {
	return s.admin.Act(ctx, a, request, permission, "report.export", func(q *db.Queries) (string, error) {
		return name, read(q)
	})
}

func (s *Service) FinanceCSV(ctx context.Context, a auth.Actor, request string, f Filter) (Table, error) {
	t := Table{Name: "finance", Header: []string{"day", "currency", "gross", "refunds", "net", "paid_orders", "deposits", "commission", "payouts"}}
	report, err := s.Finance(ctx, a, f.Range, f.Currency)
	if err != nil {
		return t, err
	}
	err = s.export(ctx, a, request, t.Name, func(*db.Queries) error {
		for _, d := range report.Days {
			t.Rows = append(t.Rows, []string{d.Day, d.Currency, num(d.Gross), num(d.Refunds), num(d.Net), num(d.PaidOrders), num(d.Deposits), num(d.Commission), num(d.Payouts)})
		}
		return nil
	})
	return t, err
}

func (s *Service) OrdersCSV(ctx context.Context, a auth.Actor, request string, f Filter) (Table, error) {
	t := Table{Name: "orders", Header: []string{"id", "created_at", "number", "user_id", "kind", "state", "plan", "subtotal", "discount", "amount", "currency"}}
	limit, err := f.limit()
	if err != nil || !orderStates[f.State] || currency(f.Currency) != nil {
		return t, auth.Invalid
	}
	if err = s.check(ctx, a); err != nil {
		return t, err
	}
	w, err := s.window(ctx, f.Range)
	if err != nil {
		return t, err
	}
	err = s.export(ctx, a, request, t.Name, func(q *db.Queries) error {
		rows, err := q.OrderExport(ctx, db.OrderExportParams{Since: w.since, Until: w.until, FilterState: f.State, FilterCurrency: f.Currency, CursorID: f.Cursor, RowLimit: limit})
		for _, r := range rows {
			t.Rows = append(t.Rows, []string{r.ID.String(), when(r.CreatedAt), cell(r.Number), r.UserID.String(), r.Kind, r.State, cell(r.Plan), num(r.Subtotal), num(r.Discount), num(r.Amount), r.Currency})
		}
		if len(rows) == int(limit) {
			t.Next = rows[len(rows)-1].ID
		}
		return err
	})
	return t, err
}

func (s *Service) CommissionsCSV(ctx context.Context, a auth.Actor, request string, f Filter) (Table, error) {
	t := Table{Name: "commissions", Header: []string{"id", "created_at", "inviter_id", "invitee_id", "order_id", "currency", "rate_bps", "amount", "state", "release_at"}}
	limit, err := f.limit()
	if err != nil || !commissionStates[f.State] || currency(f.Currency) != nil {
		return t, auth.Invalid
	}
	if err = s.check(ctx, a); err != nil {
		return t, err
	}
	w, err := s.window(ctx, f.Range)
	if err != nil {
		return t, err
	}
	err = s.export(ctx, a, request, t.Name, func(q *db.Queries) error {
		rows, err := q.CommissionExport(ctx, db.CommissionExportParams{Since: w.since, Until: w.until, FilterState: f.State, FilterCurrency: f.Currency, CursorID: f.Cursor, RowLimit: limit})
		for _, r := range rows {
			t.Rows = append(t.Rows, []string{r.ID.String(), when(r.CreatedAt), r.InviterID.String(), r.InviteeID.String(), r.OrderID.String(), r.Currency, strconv.Itoa(int(r.RateBps)), num(r.Amount), r.State, when(r.ReleaseAt)})
		}
		if len(rows) == int(limit) {
			t.Next = rows[len(rows)-1].ID
		}
		return err
	})
	return t, err
}

type Balance struct {
	Currency string `json:"currency"`
	Kind     string `json:"kind"`
	Balance  int64  `json:"balance,string"`
}

type UserOrder struct {
	ID        ID                 `json:"id"`
	CreatedAt pgtype.Timestamptz `json:"created_at"`
	Number    string             `json:"number"`
	Kind      string             `json:"kind"`
	State     string             `json:"state"`
	Amount    int64              `json:"amount,string"`
	Currency  string             `json:"currency"`
}

type User struct {
	Profile       db.AdminUserRow                `json:"profile"`
	Subscriptions []db.AdminUserSubscriptionsRow `json:"subscriptions"`
	Balances      []Balance                      `json:"balances"`
	Orders        []UserOrder                    `json:"orders"`
	OpenTickets   int64                          `json:"open_tickets"`
}

// User 供客服查询单个用户，需要 users.read。只读，不提供代管操作。
func (s *Service) User(ctx context.Context, a auth.Actor, id ID) (User, error) {
	out := User{Balances: []Balance{}, Orders: []UserOrder{}}
	if err := s.admin.Check(ctx, a, "users.read"); err != nil {
		return out, err
	}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if out.Profile, err = q.AdminUser(ctx, id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return auth.NotFound
			}
			return err
		}
		if out.Subscriptions, err = q.AdminUserSubscriptions(ctx, id); err != nil {
			return err
		}
		balances, err := q.AdminUserBalances(ctx, id)
		if err != nil {
			return err
		}
		for _, b := range balances {
			out.Balances = append(out.Balances, Balance(b))
		}
		orders, err := q.AdminUserOrders(ctx, id)
		if err != nil {
			return err
		}
		for _, o := range orders {
			out.Orders = append(out.Orders, UserOrder(o))
		}
		out.OpenTickets, err = q.AdminUserOpenTickets(ctx, id)
		return err
	})
	return out, err
}
