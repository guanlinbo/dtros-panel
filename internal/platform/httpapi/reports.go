package httpapi

import (
	"context"
	"encoding/csv"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/report"
)

// ReportAPI 挂载管理统计、导出、用户详情，并向 /metrics 提供业务指标。
type ReportAPI struct {
	Identity IdentityAPI
	Reports  *report.Service
}

func span(x call) report.Range {
	q := x.http.URL.Query()
	return report.Range{Zone: q.Get("tz"), From: q.Get("from"), To: q.Get("to")}
}

func filter(x call) (report.Filter, error) {
	q := x.http.URL.Query()
	f := report.Filter{Range: span(x), State: q.Get("state"), Currency: q.Get("currency"), Cursor: x.cursor}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return f, auth.Invalid
		}
		f.Limit = n
	}
	return f, nil
}

// table 以 CSV 附件返回导出结果。带 UTF-8 BOM 以便表格软件正确识别中文，下一页游标放在 X-Next-Cursor。
func (api ReportAPI) table(export func(context.Context, auth.Actor, string, report.Filter) (report.Table, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		x, err := api.Identity.prepare(ctx, r, administrator)
		if err != nil {
			failure(w, err)
			return
		}
		f, err := filter(x)
		if err != nil {
			failure(w, err)
			return
		}
		t, err := export(ctx, x.actor, w.Header().Get("X-Request-ID"), f)
		if err != nil {
			failure(w, err)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "text/csv; charset=utf-8")
		h.Set("Content-Disposition", `attachment; filename="`+t.Name+`.csv"`)
		h.Set("X-Content-Type-Options", "nosniff")
		if t.Next.Valid {
			h.Set("X-Next-Cursor", t.Next.String())
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte("\ufeff"))
		out := csv.NewWriter(w)
		_ = out.Write(t.Header)
		_ = out.WriteAll(t.Rows)
	}
}

func (api ReportAPI) Mount(r chi.Router) {
	id, s := api.Identity, api.Reports
	r.Get("/api/v1/admin/reports/overview", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Overview(ctx, x.actor)
	}))
	r.Get("/api/v1/admin/reports/finance", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Finance(ctx, x.actor, span(x), x.http.URL.Query().Get("currency"))
	}))
	r.Get("/api/v1/admin/reports/activity", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Activity(ctx, x.actor, span(x))
	}))
	r.Get("/api/v1/admin/reports/promotion", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		return s.Promotion(ctx, x.actor, span(x))
	}))
	r.Get("/api/v1/admin/reports/finance.csv", api.table(s.FinanceCSV))
	r.Get("/api/v1/admin/reports/orders.csv", api.table(s.OrdersCSV))
	r.Get("/api/v1/admin/reports/commissions.csv", api.table(s.CommissionsCSV))
	r.Get("/api/v1/admin/users/{user}", endpoint(id, administrator, func(ctx context.Context, x call, _ empty) (any, error) {
		u, err := pathID(x, "user")
		if err != nil {
			return nil, err
		}
		return s.User(ctx, x.actor, u)
	}))
}

// Collector 返回业务指标采集器，由路由注册到 /metrics。
func (api ReportAPI) Collector() prometheus.Collector {
	return &business{read: api.Reports.Snapshot, ttl: 15 * time.Second}
}

var (
	businessUp = prometheus.NewDesc("dtros_business_up", "Whether the last business metrics query succeeded.", nil, nil)
	gaugeDescs = map[string]*prometheus.Desc{
		"reconciliations": prometheus.NewDesc("dtros_reconciliations_open", "Unresolved payment reconciliations.", nil, nil),
		"tickets":         prometheus.NewDesc("dtros_tickets", "Tickets that are not closed, by state.", []string{"state"}, nil),
		"nodes":           prometheus.NewDesc("dtros_nodes", "Nodes by status.", []string{"status"}, nil),
		"notifications":   prometheus.NewDesc("dtros_notifications", "External notifications pending, and failed in the last 24 hours.", []string{"state"}, nil),
		"orders":          prometheus.NewDesc("dtros_orders_paying_overdue", "Paying orders past expiry by more than 5 minutes.", nil, nil),
		"traffic":         prometheus.NewDesc("dtros_traffic_reports_stalled", "Traffic reports unsettled for more than 10 minutes.", nil, nil),
		"withdrawals":     prometheus.NewDesc("dtros_withdrawals_open", "Withdrawals pending or approved but unpaid.", nil, nil),
		"queue":           prometheus.NewDesc("dtros_queue_jobs", "River jobs by state; discarded counts the last 24 hours.", []string{"state"}, nil),
	}
)

// business 在抓取时查询数据库，结果缓存 ttl，避免高频抓取压垮数据库。
type business struct {
	read func(context.Context) (report.Snapshot, error)
	ttl  time.Duration

	mu   sync.Mutex
	at   time.Time
	last report.Snapshot
	ok   bool
}

func (b *business) Describe(ch chan<- *prometheus.Desc) {
	ch <- businessUp
	for _, d := range gaugeDescs {
		ch <- d
	}
}

func (b *business) Collect(ch chan<- prometheus.Metric) {
	b.mu.Lock()
	if time.Since(b.at) >= b.ttl {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		snap, err := b.read(ctx)
		cancel()
		b.at, b.ok = time.Now(), err == nil
		if b.ok {
			b.last = snap
		}
	}
	snap, ok := b.last, b.ok
	b.mu.Unlock()
	up := 0.0
	if ok {
		up = 1
	}
	ch <- prometheus.MustNewConstMetric(businessUp, prometheus.GaugeValue, up)
	if !ok {
		return
	}
	o := snap.Operations
	gauge := func(name string, v int64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(gaugeDescs[name], prometheus.GaugeValue, float64(v), labels...)
	}
	gauge("reconciliations", o.OpenReconciliations)
	gauge("tickets", o.OpenTickets, "open")
	gauge("tickets", o.WaitingTickets, "waiting")
	gauge("nodes", o.NodesOnline, "online")
	gauge("nodes", o.NodesOffline, "offline")
	gauge("nodes", o.NodesMaintenance, "maintenance")
	gauge("notifications", o.NotificationsPending, "pending")
	gauge("notifications", o.NotificationsFailed, "failed")
	gauge("orders", o.OrdersOverdue)
	gauge("traffic", o.TrafficStalled)
	gauge("withdrawals", o.WithdrawalsOpen)
	// 固定输出常见状态，没有任务时为 0，告警表达式不必处理序列缺失。
	for _, state := range []string{"available", "retryable", "running", "scheduled", "discarded"} {
		gauge("queue", snap.Queue[state], state)
	}
}
