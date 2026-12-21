package nodeagent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"dtros.panel/backend/internal/nodes"
)

func uuid(t *testing.T) nodes.ID {
	t.Helper()
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return pgtype.UUID{Bytes: b, Valid: true}
}

func credential() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// certificate 生成仅供测试的自签名证书并写入临时目录。
func certificate(t *testing.T, dir string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "node.test"}, DNSNames: []string{"node.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := x509.MarshalECPrivateKey(key)
	cert, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	_ = os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600)
	_ = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: pk}), 0600)
	return cert, keyPath
}

func policy(t *testing.T, scope string, target nodes.ID, action string, rules []nodes.Rule) nodes.Snapshot {
	t.Helper()
	normalized, err := nodes.Normalize(rules)
	if err != nil {
		t.Fatal(err)
	}
	p := nodes.Payload{PolicyID: uuid(t), Scope: scope, Target: target, VersionID: uuid(t), Revision: 1, DefaultAction: action, Rules: normalized}
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	return nodes.Snapshot{Payload: string(raw), Digest: hex.EncodeToString(sum[:])}
}

// panel 是只实现节点接口的假面板，记录回执与流量上报。
type panel struct {
	mu       sync.Mutex
	config   nodes.NodeConfig
	reports  []nodes.Report
	receipts []nodes.NewReceipt
	token    string
	renewed  string
	confirm  string
	// endpoints 记录节点上报的端点；rejectEndpoints 为真时返回 400。
	endpoints       []nodes.EndpointReport
	rejectEndpoints bool
}

func (p *panel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if auth := r.Header.Get("Authorization"); auth != "Node "+p.token && (p.renewed == "" || auth != "Node "+p.renewed) {
		w.WriteHeader(401)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var data any
	switch r.URL.Path {
	case "/api/v1/node/snapshot":
		data = p.config
	case "/api/v1/node/credential":
		p.renewed = "node_" + strings.Repeat("R", 52)
		data = nodes.Renewed{Token: p.renewed}
	case "/api/v1/node/credential/confirm":
		p.confirm = r.Header.Get("Authorization")
	case "/api/v1/node/endpoints":
		if p.rejectEndpoints {
			w.WriteHeader(400)
			return
		}
		var in nodes.EndpointReport
		_ = json.NewDecoder(r.Body).Decode(&in)
		p.endpoints = append(p.endpoints, in)
	case "/api/v1/node/heartbeat":
	case "/api/v1/node/routing/receipts":
		var in nodes.NewReceipt
		_ = json.NewDecoder(r.Body).Decode(&in)
		p.receipts = append(p.receipts, in)
	case "/api/v1/node/traffic":
		var in struct{ Reports []nodes.Report }
		_ = json.NewDecoder(r.Body).Decode(&in)
		p.reports = append(p.reports, in.Reports...)
		out := make([]nodes.Outcome, len(in.Reports))
		for i := range out {
			out[i].Status = "settled"
		}
		data = out
	default:
		w.WriteHeader(404)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": "ok", "data": data})
}

func (p *panel) set(c nodes.NodeConfig) {
	p.mu.Lock()
	p.config = c
	p.mu.Unlock()
}

type fixture struct {
	agent  *agent
	panel  *panel
	cred   string
	sub    nodes.ID
	target netip.AddrPort
	dir    string
}

func echo(t *testing.T) netip.AddrPort {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer func() { _ = c.Close() }(); _, _ = io.Copy(c, c) }()
		}
	}()
	return l.Addr().(*net.TCPAddr).AddrPort()
}

func setup(t *testing.T, routing []nodes.Snapshot) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{panel: &panel{token: "node_" + strings.Repeat("a", 40)}, cred: credential(), dir: dir, target: echo(t)}
	f.sub = uuid(t)
	node := uuid(t)
	if routing == nil {
		routing = []nodes.Snapshot{}
	}
	f.panel.set(nodes.NodeConfig{NodeID: node, Routing: routing, Users: []nodes.Subscriber{{
		User: nodes.User{SubscriptionID: f.sub, Credential: f.cred, DeviceLimit: 1}, VersionID: uuid(t),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
	}}})
	server := httptest.NewServer(f.panel)
	t.Cleanup(server.Close)
	_ = os.WriteFile(filepath.Join(dir, "token"), []byte(f.panel.token+"\n"), 0600)
	a, err := newAgent(Config{Panel: server.URL, TokenFile: filepath.Join(dir, "token"), StateDir: filepath.Join(dir, "state"),
		NodeID: node, Capacity: 16, Ports: map[uint16]bool{f.target.Port(): true}})
	if err != nil {
		t.Fatal(err)
	}
	// 测试目标在回环地址，替换公网检查与解析器；生产路径由 TestPublic 覆盖。
	a.permit = func(ip netip.Addr) bool { return ip.IsLoopback() }
	a.resolve = func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{f.target.Addr()}, nil }
	f.agent = a
	return f
}

// start 运行 serve，返回 Trojan 与桥接地址以及停止函数。
func (f *fixture) start(t *testing.T) (string, string, func()) {
	t.Helper()
	cert, key := certificate(t, f.dir)
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	trojan, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}})
	if err != nil {
		t.Fatal(err)
	}
	local, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.agent.serve(ctx, trojan, local) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.agent.mu.Lock()
		ready := f.agent.live != nil
		f.agent.mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("snapshot not applied")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return trojan.Addr().String(), local.Addr().String(), func() {
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func address(dst netip.AddrPort) []byte {
	out := []byte{1}
	ip := dst.Addr().As4()
	out = append(out, ip[:]...)
	return binary.BigEndian.AppendUint16(out, dst.Port())
}

func trojanHeader(cred string, dst netip.AddrPort) []byte {
	sum := sha256.Sum224([]byte(cred))
	out := []byte(hex.EncodeToString(sum[:]) + "\r\n\x01")
	out = append(out, address(dst)...)
	return append(out, '\r', '\n')
}

// roundTrip 发送请求头与载荷，返回回显内容；连接被拒时返回空。
func roundTrip(t *testing.T, conn net.Conn, header []byte, payload string) string {
	t.Helper()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write(append(header, payload...)); err != nil {
		return ""
	}
	buf := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, buf); err != nil {
		return ""
	}
	return string(buf)
}

func TestTrojanRelayAndTraffic(t *testing.T) {
	f := setup(t, nil)
	addr, _, stop := f.start(t)
	dial := func() net.Conn {
		c, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := dial()
	if got := roundTrip(t, c, trojanHeader(f.cred, f.target), "ping"); got != "ping" {
		t.Fatalf("echo = %q", got)
	}
	_ = c.Close()
	bad := dial()
	if got := roundTrip(t, bad, trojanHeader(credential(), f.target), "ping"); got != "" {
		t.Fatal("unknown credential relayed")
	}
	_ = bad.Close()
	port := dial()
	other := netip.AddrPortFrom(f.target.Addr(), f.target.Port()+1)
	if got := roundTrip(t, port, trojanHeader(f.cred, other), "ping"); got != "" {
		t.Fatal("unlisted port relayed")
	}
	_ = port.Close()
	time.Sleep(50 * time.Millisecond)
	stop()
	f.panel.mu.Lock()
	defer f.panel.mu.Unlock()
	if len(f.panel.reports) != 1 {
		t.Fatalf("reports = %d", len(f.panel.reports))
	}
	r := f.panel.reports[0]
	if r.SubscriptionID != f.sub || r.Sequence != 0 || r.UploadTotal != 4 || r.DownloadTotal != 4 || r.Epoch != f.agent.epoch {
		t.Fatalf("report = %+v", r)
	}
	if _, err := os.Stat(filepath.Join(f.agent.cfg.StateDir, pendingFile)); !os.IsNotExist(err) {
		t.Fatal("pending file kept after success")
	}
}

func socksConnect(t *testing.T, addr, user, pass string, dst netip.AddrPort) (net.Conn, byte) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(c)
	_, _ = c.Write([]byte{5, 1, 2})
	var b [2]byte
	if _, err = io.ReadFull(r, b[:]); err != nil || b != [2]byte{5, 2} {
		t.Fatalf("method = %v %v", b, err)
	}
	msg := append([]byte{1, byte(len(user))}, user...)
	msg = append(append(msg, byte(len(pass))), pass...)
	_, _ = c.Write(msg)
	if _, err = io.ReadFull(r, b[:]); err != nil {
		t.Fatal(err)
	}
	if b[1] != 0 {
		return c, 0xff
	}
	_, _ = c.Write(append([]byte{5, 1, 0}, address(dst)...))
	var reply [10]byte
	if _, err = io.ReadFull(r, reply[:]); err != nil {
		t.Fatal(err)
	}
	return c, reply[1]
}

func TestBridgeAuthorizesBySubscription(t *testing.T) {
	deny := policy(t, "global", pgtype.UUID{}, "allow", []nodes.Rule{{Priority: 1, Action: "deny", Kind: "network", Value: "127.0.0.2/32"}})
	f := setup(t, []nodes.Snapshot{deny})
	_, local, stop := f.start(t)
	defer stop()
	id := f.sub.String()
	c, code := socksConnect(t, local, id, f.agent.bridgePassword(id), f.target)
	if code != 0 {
		t.Fatalf("connect code = %d", code)
	}
	if got := roundTrip(t, c, nil, "hello"); got != "hello" {
		t.Fatalf("echo = %q", got)
	}
	_ = c.Close()
	if _, code = socksConnect(t, local, id, "wrong", f.target); code != 0xff {
		t.Fatal("wrong bridge password accepted")
	}
	other := uuid(t).String()
	if _, code = socksConnect(t, local, other, f.agent.bridgePassword(other), f.target); code != 2 {
		t.Fatalf("unknown subscription code = %d", code)
	}
	if _, code = socksConnect(t, local, id, f.agent.bridgePassword(id), netip.MustParseAddrPort("127.0.0.2:"+itoa(f.target.Port()))); code != 2 {
		t.Fatalf("policy denied code = %d", code)
	}
}

func itoa(p uint16) string { return big.NewInt(int64(p)).String() }

func TestRevocationClosesStream(t *testing.T) {
	f := setup(t, nil)
	addr, _, stop := f.start(t)
	defer stop()
	c, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if roundTrip(t, c, trojanHeader(f.cred, f.target), "a") != "a" {
		t.Fatal("relay failed")
	}
	cfg := f.panel.config
	cfg.Users = []nodes.Subscriber{}
	f.panel.set(cfg)
	if err = f.agent.syncConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err = c.Read(make([]byte, 1)); err == nil {
		t.Fatal("revoked stream still open")
	}
}

func TestReadRequest(t *testing.T) {
	sum := sha256.Sum224([]byte("x"))
	key := hex.EncodeToString(sum[:])
	cases := map[string]struct {
		raw  string
		ok   bool
		host string
	}{
		"ipv4":        {key + "\r\n\x01\x01\x01\x02\x03\x04\x01\xbb\r\n", true, ""},
		"domain":      {key + "\r\n\x01\x03\x0bexample.com\x01\xbb\r\n", true, "example.com"},
		"ip literal":  {key + "\r\n\x01\x03\x071.2.3.4\x01\xbb\r\n", true, ""},
		"udp":         {key + "\r\n\x03\x01\x01\x02\x03\x04\x01\xbb\r\n", true, ""},
		"bind":        {key + "\r\n\x02\x01\x01\x02\x03\x04\x01\xbb\r\n", false, ""},
		"bad hex":     {strings.Repeat("z", 56) + "\r\n\x01\x01\x01\x02\x03\x04\x01\xbb\r\n", false, ""},
		"zero port":   {key + "\r\n\x01\x01\x01\x02\x03\x04\x00\x00\r\n", false, ""},
		"missing lf":  {key + "\r\n\x01\x01\x01\x02\x03\x04\x01\xbb\r", false, ""},
		"bad atyp":    {key + "\r\n\x01\x09\x01\x02\x03\x04\x01\xbb\r\n", false, ""},
		"empty name":  {key + "\r\n\x01\x03\x00\x01\xbb\r\n", false, ""},
		"short input": {key[:10], false, ""},
	}
	for name, c := range cases {
		req, err := readRequest(bufio.NewReader(strings.NewReader(c.raw)))
		if (err == nil) != c.ok || (c.ok && (req.host != c.host || req.port != 443 || req.key != sum)) {
			t.Errorf("%s: req=%+v err=%v", name, req, err)
		}
		if (name == "udp") != req.udp {
			t.Errorf("%s: udp flag %v", name, req.udp)
		}
		if name == "ip literal" && req.addr != netip.MustParseAddr("1.2.3.4") {
			t.Errorf("ip literal not parsed as address: %v", req.addr)
		}
	}
}

func TestPublic(t *testing.T) {
	for _, s := range []string{"8.8.8.8", "2606:4700:4700::1111", "1.1.1.1"} {
		if !public(netip.MustParseAddr(s)) {
			t.Errorf("%s should be public", s)
		}
	}
	for _, s := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "172.16.0.1", "169.254.169.254", "100.64.0.1", "0.0.0.0",
		"::1", "fe80::1", "fc00::1", "224.0.0.1", "198.18.0.1", "2001:db8::1", "64:ff9b::808:808", "255.255.255.255"} {
		if public(netip.MustParseAddr(s)) {
			t.Errorf("%s should not be public", s)
		}
	}
}

func TestCompileRejectsInvalidSnapshots(t *testing.T) {
	node, sub := uuid(t), uuid(t)
	user := nodes.Subscriber{User: nodes.User{SubscriptionID: sub, Credential: credential(), DeviceLimit: 1}, VersionID: uuid(t)}
	ok := nodes.NodeConfig{NodeID: node, Users: []nodes.Subscriber{user}, Routing: []nodes.Snapshot{}}
	if _, _, err := compile(ok, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	dup := ok
	dup.Users = []nodes.Subscriber{user, user}
	if _, _, err := compile(dup, nil, time.Now()); err == nil {
		t.Error("duplicate subscription accepted")
	}
	tampered := policy(t, "global", pgtype.UUID{}, "allow", nil)
	tampered.Digest = strings.Repeat("0", 64)
	bad := ok
	bad.Routing = []nodes.Snapshot{tampered}
	if _, r, err := compile(bad, nil, time.Now()); err == nil || r == nil || r.ErrorCode != "digest_mismatch" {
		t.Errorf("digest mismatch: %v %+v", err, r)
	}
	country := ok
	country.Routing = []nodes.Snapshot{policy(t, "global", pgtype.UUID{}, "allow", []nodes.Rule{{Priority: 1, Action: "deny", Kind: "country", Value: "CN"}})}
	if _, r, err := compile(country, nil, time.Now()); err == nil || r == nil || r.ErrorCode != "country_data_required" {
		t.Errorf("country without data: %v %+v", err, r)
	}
	foreign := ok
	foreign.Routing = []nodes.Snapshot{policy(t, "node", uuid(t), "allow", nil)}
	if _, _, err := compile(foreign, nil, time.Now()); err == nil {
		t.Error("policy for another node accepted")
	}
	s, _, err := compile(nodes.NodeConfig{NodeID: node, Users: []nodes.Subscriber{user},
		Routing: []nodes.Snapshot{policy(t, "subscription", sub, "deny", []nodes.Rule{{Priority: 1, Action: "allow", Kind: "suffix", Value: "example.com"}})}}, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	g := s.users[s.keys[sub]]
	if !s.allows(g, "www.example.com", netip.MustParseAddr("1.2.3.4"), "") || s.allows(g, "other.test", netip.MustParseAddr("1.2.3.4"), "") {
		t.Error("subscription policy not applied")
	}
}

func TestCountries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cc.csv")
	_ = os.WriteFile(path, []byte("# test\n1.0.0.0/8,AU\n1.2.0.0/16,CN\n2001:200::/23,JP\n"), 0600)
	db, err := loadCountries(path)
	if err != nil {
		t.Fatal(err)
	}
	if db.lookup(netip.MustParseAddr("1.2.3.4")) != "CN" || db.lookup(netip.MustParseAddr("1.3.0.1")) != "AU" ||
		db.lookup(netip.MustParseAddr("2001:200::1")) != "JP" || db.lookup(netip.MustParseAddr("9.9.9.9")) != "" {
		t.Error("longest prefix lookup failed")
	}
	_ = os.WriteFile(path, []byte("1.2.3.4/8,CN\n"), 0600)
	if _, err = loadCountries(path); err == nil {
		t.Error("unmasked prefix accepted")
	}
}

func TestPendingReplay(t *testing.T) {
	f := setup(t, nil)
	stale := []nodes.Report{{SubscriptionID: f.sub, Epoch: uuid(t), Sequence: 3, MeasuredAt: pgtype.Timestamptz{Time: time.Now().UTC().Truncate(time.Microsecond), Valid: true}, UploadTotal: 10, DownloadTotal: 20}}
	if err := savePending(f.agent.cfg.StateDir, stale); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadPending(f.agent.cfg.StateDir)
	if err != nil || len(loaded) != 1 {
		t.Fatal(loaded, err)
	}
	f.agent.pending = loaded
	f.panel.token = "node_" + strings.Repeat("b", 40)
	f.agent.flush(context.Background())
	if len(f.agent.pending) != 1 {
		t.Fatal("failed upload dropped batch")
	}
	f.panel.token = strings.TrimSpace(f.agent.token)
	f.agent.flush(context.Background())
	if len(f.agent.pending) != 0 || len(f.panel.reports) != 1 {
		t.Fatal("replay not delivered")
	}
	raw, _ := json.Marshal(f.panel.reports[0])
	want, _ := json.Marshal(stale[0])
	if !bytes.Equal(raw, want) {
		t.Errorf("replayed %s want %s", raw, want)
	}
}

func TestMeterRateLimit(t *testing.T) {
	m := &meter{bps: 8 * minBurst}
	ctx := context.Background()
	start := time.Now()
	_ = m.wait(ctx, minBurst)
	_ = m.wait(ctx, minBurst/2)
	if elapsed := time.Since(start); elapsed < 400*time.Millisecond {
		t.Errorf("rate limit not applied, elapsed %v", elapsed)
	}
	free := &meter{}
	start = time.Now()
	_ = free.wait(ctx, 1<<30)
	if time.Since(start) > 50*time.Millisecond {
		t.Error("unlimited meter waited")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if (&meter{bps: 8}).wait(cancelled, 1<<20) == nil {
		t.Error("cancelled wait returned nil")
	}
}

// TestTrojanDeviceLimit 验证同一订阅同时活动的来源 IP 不超过 device_limit（夹具为 1），同一来源可多连接。
func TestTrojanDeviceLimit(t *testing.T) {
	f := setup(t, nil)
	addr, _, stop := f.start(t)
	defer stop()
	dial := func(source string) net.Conn {
		d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(source)}}
		raw, err := d.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		return tls.Client(raw, &tls.Config{InsecureSkipVerify: true})
	}
	first := dial("127.0.0.1")
	defer func() { _ = first.Close() }()
	if got := roundTrip(t, first, trojanHeader(f.cred, f.target), "one"); got != "one" {
		t.Fatalf("first device = %q", got)
	}
	same := dial("127.0.0.1")
	if got := roundTrip(t, same, trojanHeader(f.cred, f.target), "two"); got != "two" {
		t.Fatalf("same device second connection = %q", got)
	}
	_ = same.Close()
	other := dial("127.0.0.2")
	if got := roundTrip(t, other, trojanHeader(f.cred, f.target), "three"); got != "" {
		t.Fatal("second device admitted beyond device_limit")
	}
	_ = other.Close()
	_ = first.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		again := dial("127.0.0.2")
		got := roundTrip(t, again, trojanHeader(f.cred, f.target), "four")
		_ = again.Close()
		if got == "four" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("device slot not released")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
