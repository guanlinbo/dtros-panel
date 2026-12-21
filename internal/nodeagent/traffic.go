package nodeagent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"dtros.panel/backend/internal/nodes"
)

const (
	pendingFile = "pending-traffic.json"
	maxReports  = 200
	minBurst    = 64 << 10
)

// meter 是订阅在本进程计数世代内的累计计数与共享限速桶。
type meter struct {
	id       nodes.ID
	up, down atomic.Int64
	streams  int
	sequence int64
	sentUp   int64
	sentDown int64

	mu     sync.Mutex
	bps    int64
	tokens float64
	last   time.Time
}

func (m *meter) add(n int64, upload bool) {
	if upload {
		m.up.Add(n)
	} else {
		m.down.Add(n)
	}
}

// wait 按订阅速率扣减字节令牌，允许短时透支后睡眠补足。rate_bps 为 0 表示不限速。
func (m *meter) wait(ctx context.Context, n int) error {
	m.mu.Lock()
	if m.bps <= 0 {
		m.mu.Unlock()
		return ctx.Err()
	}
	rate := float64(m.bps) / 8
	burst := max(rate, minBurst)
	now := time.Now()
	if m.last.IsZero() {
		m.tokens = burst
	} else {
		m.tokens = min(burst, m.tokens+now.Sub(m.last).Seconds()*rate)
	}
	m.last = now
	m.tokens -= float64(n)
	var delay time.Duration
	if m.tokens < 0 {
		delay = time.Duration(-m.tokens / rate * float64(time.Second))
	}
	m.mu.Unlock()
	if delay == 0 {
		return ctx.Err()
	}
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// newEpoch 为每次进程启动生成新的计数世代，重启后计数从零开始，面板按世代计算增量。
func newEpoch() nodes.ID {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return pgtype.UUID{Bytes: b, Valid: true}
}

// register 在快照未变化时登记连接并返回订阅计数器。
func (a *agent) register(s *stream) *meter {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.live == nil || a.live.users[s.key] != s.user || (!s.udp && !a.live.allows(s.user, s.host, s.ip, s.country)) || !a.admitLocked(s.user, s.client) {
		return nil
	}
	m := a.meters[s.user.id]
	if m == nil {
		m = &meter{id: s.user.id}
		a.meters[s.user.id] = m
	}
	m.mu.Lock()
	m.bps = s.user.bps
	m.mu.Unlock()
	m.streams++
	a.active[s] = struct{}{}
	return m
}

func (a *agent) unregister(s *stream) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.active, s)
	if m := a.meters[s.user.id]; m != nil {
		m.streams--
	}
}

func loadPending(dir string) ([]nodes.Report, error) {
	raw, err := os.ReadFile(filepath.Join(dir, pendingFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []nodes.Report
	if err != nil || json.Unmarshal(raw, &out) != nil || len(out) > maxReports {
		return nil, errors.New("cannot read pending traffic file")
	}
	return out, nil
}

// savePending 先写临时文件并同步再改名，保证崩溃后看到的是完整批次。
func savePending(dir string, reports []nodes.Report) error {
	path := filepath.Join(dir, pendingFile)
	if len(reports) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.Marshal(reports)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, pendingFile+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err = tmp.Write(raw); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// collect 为有新增计数的订阅生成下一序号的累计报告，并清理无连接且已上报完毕的计数器。
func (a *agent) collect(now time.Time) []nodes.Report {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []nodes.Report{}
	at := pgtype.Timestamptz{Time: now.UTC().Truncate(time.Microsecond), Valid: true}
	for id, m := range a.meters {
		up, down := m.up.Load(), m.down.Load()
		if up == m.sentUp && down == m.sentDown {
			if m.streams == 0 {
				delete(a.meters, id)
			}
			continue
		}
		if len(out) == maxReports {
			continue
		}
		out = append(out, nodes.Report{SubscriptionID: id, Epoch: a.epoch, Sequence: m.sequence, MeasuredAt: at, UploadTotal: up, DownloadTotal: down})
		m.sequence++
		m.sentUp, m.sentDown = up, down
	}
	return out
}

// flush 先重放已落盘批次，成功后才生成新批次。批次落盘后才发送，失败保持同一内容下次重试。
func (a *agent) flush(ctx context.Context) {
	if len(a.pending) == 0 {
		a.pending = a.collect(time.Now())
		if len(a.pending) == 0 {
			return
		}
		if err := savePending(a.cfg.StateDir, a.pending); err != nil {
			slog.Error("流量批次无法落盘，仍尝试上报", "error", err)
		}
	}
	var outcomes []nodes.Outcome
	if err := a.call(ctx, "traffic", map[string]any{"reports": a.pending}, &outcomes); err != nil {
		slog.Warn("流量上报待重试", "error", err, "reports", len(a.pending))
		return
	}
	rejected := 0
	for _, o := range outcomes {
		if o.Status == "rejected" {
			rejected++
		}
	}
	if rejected > 0 {
		slog.Warn("面板拒绝部分流量报告", "rejected", rejected)
	}
	a.pending = nil
	if err := savePending(a.cfg.StateDir, nil); err != nil {
		slog.Error("无法清除已上报的流量批次", "error", err)
	}
}
