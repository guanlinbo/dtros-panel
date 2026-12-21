package nodeagent

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"dtros.panel/backend/internal/nodes"
)

type Config struct {
	Panel, Listen, TokenFile, Certificate, PrivateKey, CountryFile, StateDir string
	// SingBox 为 sing-box 可执行文件绝对路径，ProtocolsFile 为协议文件。两者都设置时启用 VLESS+REALITY、Hysteria2 与 AnyTLS。
	SingBox, ProtocolsFile string
	// Host 为客户端连接地址（公网 IP 或域名），为空时由面板取上报来源地址。
	Host string
	// SiteListen 与 SiteDir 为自有网站的回环监听地址与静态文件目录，供 REALITY 回落；为空不启用。
	SiteListen, SiteDir string
	// Reload 收到信号时重新加载证书（证书续期后由 systemctl reload 触发）。
	Reload <-chan struct{}
	// roots 仅供测试注入受信根证书，生产为空即使用系统根证书。不经环境变量配置。
	roots    *x509.CertPool
	NodeID   nodes.ID
	Capacity int
	Ports    map[uint16]bool
}

type agent struct {
	cfg      Config
	token    string
	http     *http.Client
	geo      countries
	slots    chan struct{}
	mu       sync.Mutex
	live     *snapshot
	active   map[*stream]struct{}
	meters   map[nodes.ID]*meter
	receipts map[nodes.ID]nodes.NewReceipt
	reported map[nodes.ID]string
	epoch    nodes.ID
	pending  []nodes.Report
	secret   [32]byte
	box      *singBox
	// endpoints 为本机对外协议端点，endpointsSent 为面板已接受内容的摘要。
	endpoints     *nodes.EndpointReport
	endpointsSent [32]byte
	// clash 为 sing-box 本地控制接口，boxDevices 为最近一次连接表中各订阅保留的来源 IP。
	clash      *clashAPI
	boxDevices map[nodes.ID]map[netip.Addr]struct{}
	// site 为 Trojan 认证失败时的回落网站，未配置网站目录时为空，此时直接断开。
	site *fallback
	// permit 与 resolve 仅为测试替换，生产固定为公网地址检查与系统解析器。
	permit  func(netip.Addr) bool
	resolve func(context.Context, string) ([]netip.Addr, error)
}

// checkPanel 要求面板地址为源地址，除回环 IP 外必须 HTTPS。
func checkPanel(panel string) error {
	u, err := url.Parse(panel)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("panel must be an origin")
	}
	ip, _ := netip.ParseAddr(u.Hostname())
	if u.Scheme != "https" && (u.Scheme != "http" || !ip.IsLoopback()) {
		return errors.New("panel HTTPS required except for loopback IPs")
	}
	return nil
}

func validToken(token string) bool {
	return strings.HasPrefix(token, "node_") && len(token) >= 32 && len(token) <= 128 && !strings.ContainsAny(token, " \r\n\t")
}

func panelClient() *http.Client {
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, IdleConnTimeout: 60 * time.Second, MaxIdleConnsPerHost: 4}
	return &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func newAgent(c Config) (*agent, error) {
	if err := checkPanel(c.Panel); err != nil {
		return nil, err
	}
	if !c.NodeID.Valid || c.Capacity < 1 || c.Capacity > 65536 || len(c.Ports) == 0 || c.Ports[0] || c.StateDir == "" {
		return nil, errors.New("invalid node id, capacity, ports or state directory")
	}
	content, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return nil, errors.New("cannot read node token file")
	}
	token := strings.TrimSpace(string(content))
	if !validToken(token) {
		return nil, errors.New("invalid node token file")
	}
	geo, err := loadCountries(c.CountryFile)
	if err != nil {
		return nil, errors.New("cannot load country file")
	}
	if err = os.MkdirAll(c.StateDir, 0700); err != nil {
		return nil, errors.New("cannot create state directory")
	}
	pending, err := loadPending(c.StateDir)
	if err != nil {
		return nil, err
	}
	c.Panel = strings.TrimRight(c.Panel, "/")
	var secret [32]byte
	_, _ = rand.Read(secret[:])
	return &agent{cfg: c, geo: geo, token: token, secret: secret, slots: make(chan struct{}, c.Capacity),
		http:   panelClient(),
		active: make(map[*stream]struct{}), meters: make(map[nodes.ID]*meter), receipts: make(map[nodes.ID]nodes.NewReceipt), reported: make(map[nodes.ID]string),
		epoch: newEpoch(), pending: pending, permit: public,
		resolve: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
	}, nil
}

type statusError int

func (e statusError) Error() string { return fmt.Sprintf("panel HTTP %d", int(e)) }

// panelCall 以节点令牌调用面板节点接口，解析统一响应包络。
func panelCall(ctx context.Context, client *http.Client, method, panel, token, path string, body, result any) error {
	var b io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return errors.New("cannot encode report")
		}
		b = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, panel+"/api/v1/node/"+path, b)
	if err != nil {
		return errors.New("invalid panel request")
	}
	req.Header.Set("Authorization", "Node "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Cache-Control", "no-store")
	res, err := client.Do(req)
	if err != nil {
		return errors.New("panel connection failed")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return statusError(res.StatusCode)
	}
	var env struct {
		Code string          `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	const max = 32 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil || len(raw) > max || json.Unmarshal(raw, &env) != nil || env.Code != "ok" || len(env.Data) == 0 {
		return errors.New("invalid panel response")
	}
	if result != nil && json.Unmarshal(env.Data, result) != nil {
		return errors.New("invalid panel data")
	}
	return nil
}

func (a *agent) call(ctx context.Context, path string, body, result any) error {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	err := panelCall(ctx, a.http, method, a.cfg.Panel, a.token, path, body, result)
	var status statusError
	if errors.As(err, &status) && (status == 401 || status == 403) {
		a.replace(nil)
	}
	return err
}

func (a *agent) replace(next *snapshot) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.live = next
	a.expireLocked(time.Now(), true)
}

func (a *agent) expireLocked(now time.Time, checkPolicies bool) {
	if a.live != nil && !now.Before(a.live.until) {
		a.live = nil
	}
	for c := range a.active {
		if a.live == nil {
			c.cancel()
			continue
		}
		g, ok := a.live.users[c.key]
		if !ok || g != c.user || (!g.expires.IsZero() && !now.Before(g.expires)) || (checkPolicies && !c.udp && !a.live.allows(g, c.host, c.ip, c.country)) {
			c.cancel()
		}
	}
}

// 快照整体切换后才排队 applied。旧版本在下次成功同步时排队 removed。
func (a *agent) syncConfig(ctx context.Context) error {
	started := time.Now()
	var cfg nodes.NodeConfig
	if err := a.call(ctx, "snapshot", nil, &cfg); err != nil {
		return err
	}
	if cfg.NodeID != a.cfg.NodeID {
		a.replace(nil)
		return errors.New("node id mismatch")
	}
	s, failure, err := compile(cfg, a.geo, started)
	if err != nil {
		a.replace(nil)
		if failure != nil {
			a.receipts[failure.VersionID] = *failure
		}
		return err
	}
	if !time.Now().Before(s.until) {
		a.replace(nil)
		return errors.New("expired snapshot")
	}
	a.replace(s)
	if a.box != nil {
		a.box.update(s.members)
	}
	for id, old := range a.reported {
		if _, ok := s.versions[id]; !ok {
			a.receipts[id] = nodes.NewReceipt{VersionID: id, State: "removed", Digest: old}
		}
	}
	for id, r := range a.receipts {
		if s.versions[id] == "" && r.State != "removed" {
			delete(a.receipts, id)
		}
	}
	for id, sum := range s.versions {
		if a.reported[id] != sum || a.receipts[id].State != "" {
			a.receipts[id] = nodes.NewReceipt{VersionID: id, State: "applied", Digest: sum}
		}
	}
	return nil
}

func (a *agent) poll(ctx context.Context) {
	err := a.syncConfig(ctx)
	if err != nil {
		slog.Warn("节点同步失败", "error", err)
	}
	a.mu.Lock()
	ready, count := a.live != nil, len(a.active)
	a.mu.Unlock()
	if ready && err == nil {
		a.reportEndpoints(ctx)
		if err = a.call(ctx, "heartbeat", map[string]int{"load_bps": count * 10000 / a.cfg.Capacity, "connections": count}, nil); err != nil {
			slog.Warn("心跳失败", "error", err)
		}
	}
	sent := 0
	for id, r := range a.receipts {
		if !ready && r.State != "failed" {
			continue
		}
		if err := a.call(ctx, "routing/receipts", r, nil); err != nil {
			slog.Warn("路由回执待重试", "error", err)
			break
		}
		if r.State == "removed" {
			delete(a.reported, id)
		} else {
			a.reported[id] = r.Digest
		}
		delete(a.receipts, id)
		sent++
		if sent >= 8 {
			break
		}
	}
}

// every 周期执行 fn。jitter 为真时每次间隔在 80% 至 120% 之间随机，避免节点与面板之间出现固定节奏。
func every(ctx context.Context, interval time.Duration, jitter bool, fn func(context.Context)) {
	for ctx.Err() == nil {
		fn(ctx)
		wait := interval
		if jitter {
			wait = interval*4/5 + time.Duration(mrand.Int64N(int64(interval*2/5)))
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// Run 加载证书与协议文件后启动监听，直到 ctx 取消。
func Run(parent context.Context, c Config) error {
	a, err := newAgent(c)
	if err != nil {
		return err
	}
	defer a.http.CloseIdleConnections()
	if (c.SingBox == "") != (c.ProtocolsFile == "") {
		return errors.New("sing-box path and protocols file must be set together")
	}
	if c.SiteListen != "" {
		stopSite, err := startSite(parent, c.SiteListen, c.SiteDir, c.Certificate, c.PrivateKey)
		if err != nil {
			return err
		}
		defer stopSite()
	}
	var local net.Listener
	var protocols *Protocols
	if c.ProtocolsFile != "" {
		loaded, err := LoadProtocols(c.ProtocolsFile, c.Certificate, c.PrivateKey)
		if err != nil {
			return err
		}
		protocols = &loaded
		version, err := singBoxVersion(parent, c.SingBox)
		if err != nil {
			return err
		}
		if local, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return errors.New("cannot listen on loopback bridge")
		}
		a.box = a.newSingBox(c.SingBox, loaded, local.Addr().(*net.TCPAddr).Port)
		slog.Info("已启用 sing-box 协议", "version", version)
	}
	report, err := buildEndpoints(c, protocols, c.roots)
	if err != nil {
		if local != nil {
			_ = local.Close()
		}
		return err
	}
	a.endpoints = &report
	// Trojan 仅在显式配置监听地址时启用。配置了网站目录时，认证失败或非 Trojan 的连接回落到自有网站，否则直接断开。
	var trojan net.Listener
	if c.Listen != "" && c.SiteDir != "" {
		a.site = newFallback(c.SiteDir)
		defer a.site.shutdown()
	}
	if c.Listen != "" {
		reload := &certReloader{certFile: c.Certificate, keyFile: c.PrivateKey}
		_, err := reload.get(nil)
		if err == nil {
			// ALPN 只给 http/1.1，与回落网站一致；Trojan 客户端不依赖 ALPN。
			trojan, err = tls.Listen("tcp", c.Listen, &tls.Config{GetCertificate: reload.get, MinVersion: tls.VersionTLS12, SessionTicketsDisabled: true,
				NextProtos: []string{"http/1.1"}})
		}
		if err != nil {
			if local != nil {
				_ = local.Close()
			}
			return errors.New("cannot load Trojan certificate or listen on configured address")
		}
	}
	if trojan == nil && local == nil {
		return errors.New("no protocol enabled: set DTROS_NODE_LISTEN or sing-box protocols")
	}
	return a.serve(parent, trojan, local)
}

func (a *agent) newSingBox(bin string, p Protocols, port int) *singBox {
	if api, err := freeLoopbackPort(); err == nil {
		a.clash = &clashAPI{addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(api)), secret: rand.Text()}
	}
	return &singBox{
		bin: bin, dir: a.cfg.StateDir, protocols: p, bridgePort: port, password: a.bridgePassword, minReload: minReload, clash: a.clash,
		placeholder: member{id: "00000000-0000-0000-0000-000000000000", credential: a.bridgePassword("placeholder")},
		notify:      make(chan struct{}, 1),
	}
}

// accept 循环接受连接，超过容量时直接关闭。
func (a *agent) accept(ctx context.Context, wg *sync.WaitGroup, l net.Listener, handle func(context.Context, net.Conn)) error {
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() == nil {
				return errors.New("node listener stopped")
			}
			return nil
		}
		select {
		case a.slots <- struct{}{}:
			wg.Go(func() {
				defer func() { <-a.slots }()
				defer func() { _ = conn.Close() }()
				handle(ctx, conn)
			})
		default:
			_ = conn.Close()
		}
	}
}

// serve 运行 Trojan 监听、可选的本地桥接与后台同步，退出前做最后一次流量上报。
func (a *agent) serve(parent context.Context, trojan, local net.Listener) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type entry struct {
		l      net.Listener
		handle func(context.Context, net.Conn)
	}
	var listeners []entry
	if trojan != nil {
		listeners = append(listeners, entry{trojan, a.handle})
	}
	if local != nil {
		listeners = append(listeners, entry{local, a.bridge})
	}
	for _, e := range listeners {
		stop := context.AfterFunc(ctx, func() { _ = e.l.Close() })
		defer stop()
		defer func() { _ = e.l.Close() }()
	}
	var wg sync.WaitGroup
	wg.Go(func() { every(ctx, 15*time.Second, true, a.poll) })
	wg.Go(func() { every(ctx, 15*time.Second, true, a.flush) })
	wg.Go(func() {
		every(ctx, time.Second, false, func(context.Context) {
			a.mu.Lock()
			a.expireLocked(time.Now(), false)
			a.mu.Unlock()
		})
	})
	if a.box != nil {
		wg.Go(func() { a.box.run(ctx) })
		wg.Go(func() { every(ctx, time.Second, false, a.enforceDevices) })
		wg.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-a.cfg.Reload:
					slog.Info("收到重载信号，sing-box 将重新加载证书")
					a.box.reloadCertificates()
				}
			}
		})
	}
	slog.Info("节点监听已启动，授权快照就绪前拒绝连接")
	errs := make(chan error, len(listeners))
	for _, e := range listeners {
		wg.Go(func() {
			if err := a.accept(ctx, &wg, e.l, e.handle); err != nil {
				errs <- err
				cancel()
			}
		})
	}
	<-ctx.Done()
	wg.Wait()
	final, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	a.flush(final)
	select {
	case err := <-errs:
		return err
	default:
		return nil
	}
}
