package nodeagent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"dtros.panel/backend/internal/nodes"
)

const testPrivateKey = "uIiVTZ7iKdGg4QlHEHmENTzsbibzuDTjLCKzEtcLDV4"

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	raw, _ := json.Marshal(v)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadProtocols(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "protocols.json")
	valid := map[string]any{
		"vless_reality": map[string]any{"port": 443, "server_name": "www.example.com", "handshake_server": "www.example.com", "private_key": testPrivateKey, "short_ids": []string{"", "0123abcd"}},
		"hysteria2":     map[string]any{"port": 8443, "up_mbps": 100},
		"anytls":        map[string]any{"listen": "0.0.0.0", "port": 9443},
	}
	writeJSON(t, path, map[string]any{"vless_reality": map[string]any{"port": 443, "server_name": "node.example.com", "handshake_server": "127.0.0.1",
		"handshake_port": 10443, "private_key": testPrivateKey, "short_ids": []string{"0123abcd"}}})
	if self, err := LoadProtocols(path, "/c.pem", "/k.pem"); err != nil || self.VLESS.HandshakeServer != "127.0.0.1" || self.VLESS.HandshakePort != 10443 {
		t.Fatalf("own-site handshake target rejected: %v %+v", err, self.VLESS)
	}
	writeJSON(t, path, valid)
	p, err := LoadProtocols(path, "/c.pem", "/k.pem")
	if err != nil {
		t.Fatal(err)
	}
	if p.VLESS.Listen != "::" || p.VLESS.HandshakePort != 443 || p.VLESS.Flow != visionFlow || p.Hysteria2.Certificate != "/c.pem" || p.AnyTLS.Key != "/k.pem" {
		t.Errorf("defaults not applied: %+v %+v %+v", p.VLESS, p.Hysteria2, p.AnyTLS)
	}
	bad := []map[string]any{
		{},
		{"unknown": 1},
		{"vless_reality": map[string]any{"port": 443, "server_name": "www.example.com", "handshake_server": "www.example.com", "private_key": "short", "short_ids": []string{""}}},
		{"vless_reality": map[string]any{"port": 443, "server_name": "www.example.com", "handshake_server": "www.example.com", "private_key": testPrivateKey, "short_ids": []string{"xyz"}}},
		{"vless_reality": map[string]any{"port": 443, "server_name": "www.example.com", "handshake_server": "www.example.com", "private_key": testPrivateKey, "short_ids": []string{""}},
			"anytls": map[string]any{"port": 443}},
		{"hysteria2": map[string]any{"port": 0}},
		{"anytls": map[string]any{"port": 1, "listen": "not-an-ip"}},
	}
	for i, b := range bad {
		writeJSON(t, path, b)
		if _, err := LoadProtocols(path, "/c.pem", "/k.pem"); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestRenderRoutesEachUserToBridge(t *testing.T) {
	p := Protocols{
		VLESS:     &Reality{Listen: "::", Port: 443, ServerName: "a.example", HandshakeServer: "a.example", HandshakePort: 443, PrivateKey: testPrivateKey, ShortIDs: []string{""}, Flow: visionFlow},
		Hysteria2: &Hysteria2{Listen: "::", Port: 8443, Certificate: "/c", Key: "/k"},
		AnyTLS:    &AnyTLS{Listen: "::", Port: 9443, Certificate: "/c", Key: "/k"},
	}
	members := []member{{id: "a", credential: "ca"}, {id: "b", credential: "cb"}}
	pw := func(id string) string { return "pw-" + id }
	raw, err := render(p, members, 1080, pw, nil)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := render(p, members, 1080, pw, nil)
	if string(raw) != string(again) {
		t.Fatal("render not deterministic")
	}
	var cfg struct {
		Log       map[string]any
		Inbounds  []map[string]any
		Outbounds []map[string]any
		Route     struct {
			Rules []map[string]any
			Final string
		}
	}
	if err = json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Log["disabled"] != true || len(cfg.Inbounds) != 3 || cfg.Route.Final != outboundDeny || cfg.Outbounds[0]["tag"] != outboundDeny {
		t.Fatalf("unexpected config %s", raw)
	}
	// UDP 与 TCP 同样按用户路由到桥接，兜底规则拒绝其余入站流量。
	last := cfg.Route.Rules[len(cfg.Route.Rules)-1]
	if last["action"] != "reject" || len(last["inbound"].([]any)) != 3 || len(cfg.Route.Rules) != 3 {
		t.Errorf("guard rule missing: %v", cfg.Route.Rules)
	}
	if cfg.Outbounds[1]["username"] != "a" || cfg.Outbounds[1]["password"] != "pw-a" || cfg.Route.Rules[0]["outbound"] != "u-a" {
		t.Errorf("user routing wrong: %v %v", cfg.Outbounds[1], cfg.Route.Rules[0])
	}
	users := cfg.Inbounds[0]["users"].([]any)
	if users[0].(map[string]any)["uuid"] != nodes.VLESSUUID("ca") {
		t.Error("vless uuid not derived from credential")
	}
}

func TestVLESSUUID(t *testing.T) {
	a, b := nodes.VLESSUUID("x"), nodes.VLESSUUID("y")
	if a == b || a != nodes.VLESSUUID("x") || len(a) != 36 || a[14] != '8' || !strings.ContainsAny(a[19:20], "89ab") {
		t.Errorf("uuid %s %s", a, b)
	}
}

func freePort(t *testing.T, network string) uint16 {
	t.Helper()
	if network == "udp" {
		c, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		return uint16(c.LocalAddr().(*net.UDPAddr).Port)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return uint16(l.Addr().(*net.TCPAddr).Port)
}

func waitTCP(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := net.Dial("tcp", addr); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s not listening", addr)
}

// socksEcho 通过无认证 SOCKS5 入站连接目标并校验回显。
func socksEcho(addr string, dst netip.AddrPort, payload string) string {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return ""
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(c)
	_, _ = c.Write([]byte{5, 1, 0})
	var b [2]byte
	if _, err = io.ReadFull(r, b[:]); err != nil || b[1] != 0 {
		return ""
	}
	ip := dst.Addr().As4()
	msg := append([]byte{5, 1, 0, 1}, ip[:]...)
	_, _ = c.Write(binary.BigEndian.AppendUint16(msg, dst.Port()))
	var reply [10]byte
	if _, err = io.ReadFull(r, reply[:]); err != nil || reply[1] != 0 {
		return ""
	}
	_, _ = c.Write([]byte(payload))
	buf := make([]byte, len(payload))
	if _, err = io.ReadFull(r, buf); err != nil {
		return ""
	}
	return string(buf)
}

type client struct {
	vless, hy2, anytls string
}

// startClient 以真实 sing-box 作为客户端，为三种协议各开一个本地 SOCKS5 入站。
func startClient(t *testing.T, bin, dir, name, cred, publicKey string, p Protocols) client {
	t.Helper()
	ports := [3]uint16{freePort(t, "tcp"), freePort(t, "tcp"), freePort(t, "tcp")}
	tags := [3]string{"vless", "hy2", "anytls"}
	var inbounds []map[string]any
	var rules []map[string]any
	for i, tag := range tags {
		inbounds = append(inbounds, map[string]any{"type": "socks", "tag": "in-" + tag, "listen": "127.0.0.1", "listen_port": ports[i]})
		rules = append(rules, map[string]any{"inbound": []string{"in-" + tag}, "action": "route", "outbound": tag})
	}
	// 测试证书作为受信根证书加入客户端，不跳过校验。
	insecure := map[string]any{"enabled": true, "server_name": "node.test", "certificate_path": p.Hysteria2.Certificate}
	cfg := map[string]any{
		"log":      map[string]any{"disabled": true},
		"inbounds": inbounds,
		"outbounds": []map[string]any{
			{"type": "vless", "tag": "vless", "server": "127.0.0.1", "server_port": p.VLESS.Port, "uuid": nodes.VLESSUUID(cred), "flow": visionFlow,
				"tls": map[string]any{"enabled": true, "server_name": p.VLESS.ServerName, "utls": map[string]any{"enabled": true, "fingerprint": "chrome"},
					"reality": map[string]any{"enabled": true, "public_key": publicKey, "short_id": p.VLESS.ShortIDs[0]}}},
			{"type": "hysteria2", "tag": "hy2", "server": "127.0.0.1", "server_port": p.Hysteria2.Port, "password": cred, "tls": insecure},
			{"type": "anytls", "tag": "anytls", "server": "127.0.0.1", "server_port": p.AnyTLS.Port, "password": cred, "tls": insecure},
		},
		"route": map[string]any{"rules": rules},
	}
	path := filepath.Join(dir, name+".json")
	writeJSON(t, path, cfg)
	cmd := exec.Command(bin, "run", "-c", path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	c := client{}
	for i, p := range ports {
		addr := net.JoinHostPort("127.0.0.1", itoa(p))
		waitTCP(t, addr)
		switch i {
		case 0:
			c.vless = addr
		case 1:
			c.hy2 = addr
		default:
			c.anytls = addr
		}
	}
	return c
}

// TestSingBoxProtocols 用真实 sing-box 验证三种协议经桥接转发、计数、成员新增后重载与撤销。
// 需要 DTROS_SINGBOX 指向 sing-box 1.12 及以上可执行文件，未设置时跳过。
func TestSingBoxProtocols(t *testing.T) {
	bin := os.Getenv("DTROS_SINGBOX")
	if bin == "" {
		t.Skip("DTROS_SINGBOX not set")
	}
	version, err := singBoxVersion(context.Background(), bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("sing-box %s", version)
	out, err := exec.Command(bin, "generate", "reality-keypair").Output()
	if err != nil {
		t.Fatal(err)
	}
	var private, public string
	for line := range strings.Lines(string(out)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PrivateKey: "); ok {
			private = v
		}
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PublicKey: "); ok {
			public = v
		}
	}
	f := setup(t, nil)
	cert, key := certificate(t, f.dir)
	// REALITY 握手目标：本地 TLS 1.3 服务。
	pair, _ := tls.LoadX509KeyPair(cert, key)
	target, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = target.Close() }()
	go func() {
		for {
			c, err := target.Accept()
			if err != nil {
				return
			}
			go func() { defer func() { _ = c.Close() }(); _ = c.(*tls.Conn).Handshake() }()
		}
	}()
	p := Protocols{
		VLESS: &Reality{Listen: "127.0.0.1", Port: freePort(t, "tcp"), ServerName: "node.test", HandshakeServer: "127.0.0.1",
			HandshakePort: uint16(target.Addr().(*net.TCPAddr).Port), PrivateKey: private, ShortIDs: []string{"0123abcd"}, Flow: visionFlow},
		Hysteria2: &Hysteria2{Listen: "127.0.0.1", Port: freePort(t, "udp"), Certificate: cert, Key: key},
		AnyTLS:    &AnyTLS{Listen: "127.0.0.1", Port: freePort(t, "tcp"), Certificate: cert, Key: key},
	}
	trojan, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}})
	if err != nil {
		t.Fatal(err)
	}
	local, _ := net.Listen("tcp", "127.0.0.1:0")
	udpTarget, udpBlocked := udpEcho(t, "127.0.0.1"), udpEcho(t, "127.0.0.1")
	f.agent.cfg.Ports[udpTarget.Port()] = true
	f.agent.box = f.agent.newSingBox(bin, p, local.Addr().(*net.TCPAddr).Port)
	f.agent.box.minReload = 0
	reload := make(chan struct{}, 1)
	f.agent.cfg.Reload = reload
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.agent.serve(ctx, trojan, local) }()
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
	}
	defer stop()
	waitTCP(t, net.JoinHostPort("127.0.0.1", itoa(p.VLESS.Port)))
	waitTCP(t, net.JoinHostPort("127.0.0.1", itoa(p.AnyTLS.Port)))

	c1 := startClient(t, bin, f.dir, "client1", f.cred, public, p)
	for name, addr := range map[string]string{"vless": c1.vless, "hysteria2": c1.hy2, "anytls": c1.anytls} {
		if got := socksEcho(addr, f.target, "hello-"+name); got != "hello-"+name {
			t.Errorf("%s relay = %q", name, got)
		}
	}
	// UDP：客户端 SOCKS5 UDP 关联经三种协议到达节点桥接，回显成功；未列端口被丢弃。
	var udpBytes int64
	for name, addr := range map[string]string{"vless": c1.vless, "hysteria2": c1.hy2, "anytls": c1.anytls} {
		ctrl, relay, code := socksUDP(addr, "", "")
		if code != 0 {
			t.Fatalf("%s udp associate code %d", name, code)
		}
		peer := dialRelay(t, relay)
		got := ""
		for i := 0; i < 5 && got == ""; i++ {
			got = peer.exchange(udpTarget, "udp-"+name, 2*time.Second)
		}
		if got != "udp-"+name {
			t.Errorf("%s udp relay = %q", name, got)
		} else {
			udpBytes += int64(len(got))
		}
		// 同一关联内向未列端口发送，回显成功后才能说明丢弃来自端口白名单。
		if got != "" && peer.exchange(udpBlocked, "x", 500*time.Millisecond) != "" {
			t.Errorf("%s udp to unlisted port relayed", name)
		}
		_ = ctrl.Close()
	}

	// 新增订阅：sing-box 校验新配置后经 SIGHUP 重载。
	second := credential()
	cfg := f.panel.config
	cfg.Users = append(cfg.Users, nodes.Subscriber{User: nodes.User{SubscriptionID: uuid(t), Credential: second, DeviceLimit: 1}, VersionID: uuid(t),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}})
	f.panel.set(cfg)
	if err = f.agent.syncConfig(ctx); err != nil {
		t.Fatal(err)
	}
	c2 := startClient(t, bin, f.dir, "client2", second, public, p)
	deadline := time.Now().Add(20 * time.Second)
	for socksEcho(c2.anytls, f.target, "new") != "new" {
		if time.Now().After(deadline) {
			t.Fatal("added member not served after reload")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if got := socksEcho(c2.vless, f.target, "v2"); got != "v2" {
		t.Errorf("added member vless = %q", got)
	}

	// 撤销第一个订阅：桥接立即拒绝，无需等待 sing-box 重载；只有移除时不重载，第二个订阅的现有连接不中断。
	time.Sleep(time.Second) // 等新增成员的重载完成
	held := socksHold(c2.vless, f.target)
	if held == nil {
		t.Fatal("cannot hold second member connection")
	}
	defer func() { _ = held.Close() }()
	configPath := filepath.Join(f.agent.cfg.StateDir, singBoxConfig)
	beforeRevoke, _ := os.ReadFile(configPath)
	cfg.Users = cfg.Users[1:]
	f.panel.set(cfg)
	if err = f.agent.syncConfig(ctx); err != nil {
		t.Fatal(err)
	}
	for name, addr := range map[string]string{"vless": c1.vless, "hysteria2": c1.hy2, "anytls": c1.anytls} {
		if got := socksEcho(addr, f.target, "x"); got != "" {
			t.Errorf("revoked member relayed over %s", name)
		}
	}
	time.Sleep(2 * time.Second)
	if afterRevoke, _ := os.ReadFile(configPath); !bytes.Equal(beforeRevoke, afterRevoke) {
		t.Error("sing-box config rewritten for a removal")
	}
	if got := roundTrip(t, held, nil, "kept"); got != "kept" {
		t.Errorf("second member connection interrupted by removal: %q", got)
	}

	// 证书续期：替换证书文件并发出重载信号，AnyTLS 出示新证书。实测 sing-box 1.14.10 自身也会监视证书文件，重载信号作为兜底。
	leaf := func() []byte {
		c, err := tls.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(p.AnyTLS.Port)), &tls.Config{InsecureSkipVerify: true, ServerName: "node.test"})
		if err != nil {
			return nil
		}
		defer func() { _ = c.Close() }()
		return c.ConnectionState().PeerCertificates[0].Raw
	}
	time.Sleep(3 * time.Second) // 等撤销引起的重载完成，避免与证书替换混在一起
	before := leaf()
	if before == nil {
		t.Fatal("cannot read AnyTLS certificate")
	}
	certificate(t, f.dir)
	reload <- struct{}{}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if now := leaf(); now != nil && !bytes.Equal(now, before) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sing-box kept the old certificate after reload")
		}
	}
	stop()
	f.panel.mu.Lock()
	defer f.panel.mu.Unlock()
	var up, down int64
	for _, r := range f.panel.reports {
		if r.SubscriptionID == f.sub {
			up, down = r.UploadTotal, r.DownloadTotal
		}
	}
	want := int64(len("hello-vless")+len("hello-hysteria2")+len("hello-anytls")) + udpBytes
	if up < want || down < want {
		t.Errorf("first member traffic up=%d down=%d want %d", up, down, want)
	}
}

// socksHold 通过 SOCKS5 入站建立连接并完成一次回显，返回仍保持的连接。
func socksHold(addr string, dst netip.AddrPort) net.Conn {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return nil
	}
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = c.Write([]byte{5, 1, 0})
	var b [2]byte
	if _, err = io.ReadFull(c, b[:]); err != nil || b[1] != 0 {
		_ = c.Close()
		return nil
	}
	ip := dst.Addr().As4()
	_, _ = c.Write(binary.BigEndian.AppendUint16(append([]byte{5, 1, 0, 1}, ip[:]...), dst.Port()))
	var reply [10]byte
	buf := make([]byte, 4)
	if _, err = io.ReadFull(c, reply[:]); err != nil || reply[1] != 0 {
		_ = c.Close()
		return nil
	}
	if _, err = c.Write([]byte("hold")); err != nil {
		_ = c.Close()
		return nil
	}
	if _, err = io.ReadFull(c, buf); err != nil {
		_ = c.Close()
		return nil
	}
	_ = c.SetDeadline(time.Time{})
	return c
}

// closedWithin 判断连接是否在时限内被对端关闭。
func closedWithin(c net.Conn, d time.Duration) bool {
	_ = c.SetReadDeadline(time.Now().Add(d))
	var b [1]byte
	_, err := c.Read(b[:])
	var ne net.Error
	return err != nil && (!errors.As(err, &ne) || !ne.Timeout())
}
