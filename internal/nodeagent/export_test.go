package nodeagent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/subscription"
)

// TestExportedProfileConnects 用面板实际导出的 sing-box 配置驱动真实 sing-box 客户端，经四种协议连到节点，
// 并确认导出配置正常校验证书：客户端不信任测试根证书时握手失败。需要 DTROS_SINGBOX。
func TestExportedProfileConnects(t *testing.T) {
	bin := os.Getenv("DTROS_SINGBOX")
	if bin == "" {
		t.Skip("DTROS_SINGBOX not set")
	}
	out, err := exec.Command(bin, "generate", "reality-keypair").Output()
	if err != nil {
		t.Fatal(err)
	}
	var private string
	for line := range strings.Lines(string(out)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PrivateKey: "); ok {
			private = v
		}
	}
	f := setup(t, nil)
	cert, key := certificate(t, f.dir)
	pair, _ := tls.LoadX509KeyPair(cert, key)
	// REALITY 握手目标为节点自有网站，使用节点域名证书。
	site := filepath.Join(f.dir, "site")
	_ = os.MkdirAll(site, 0o755)
	_ = os.WriteFile(filepath.Join(site, "index.html"), []byte("<h1>node.test home</h1>"), 0o644)
	sitePort := freePort(t, "tcp")
	stopSite, err := startSite(context.Background(), net.JoinHostPort("127.0.0.1", itoa(sitePort)), site, cert, key)
	if err != nil {
		t.Fatal(err)
	}
	defer stopSite()
	p := Protocols{
		VLESS: &Reality{Listen: "127.0.0.1", Port: freePort(t, "tcp"), ServerName: "node.test", HandshakeServer: "127.0.0.1",
			HandshakePort: sitePort, PrivateKey: private, ShortIDs: []string{"0123abcd"}, Flow: visionFlow},
		Hysteria2: &Hysteria2{Listen: "127.0.0.1", Port: freePort(t, "udp"), Certificate: cert, Key: key, ObfsPassword: "obfs-secret"},
		AnyTLS:    &AnyTLS{Listen: "127.0.0.1", Port: freePort(t, "tcp"), Certificate: cert, Key: key},
	}
	trojan, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}})
	if err != nil {
		t.Fatal(err)
	}
	local, _ := net.Listen("tcp", "127.0.0.1:0")
	udpTarget := udpEcho(t, "127.0.0.1")
	f.agent.cfg.Ports[udpTarget.Port()] = true
	f.agent.box = f.agent.newSingBox(bin, p, local.Addr().(*net.TCPAddr).Port)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = f.agent.serve(ctx, trojan, local) }()
	defer func() { cancel(); <-done }()
	waitTCP(t, net.JoinHostPort("127.0.0.1", itoa(p.VLESS.Port)))

	// 浏览器直接访问 REALITY 端口：看到节点域名的受信证书与正常网页。
	pemBytes, _ := os.ReadFile(cert)
	trusted := x509.NewCertPool()
	trusted.AppendCertsFromPEM(pemBytes)
	browser := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{ForceAttemptHTTP2: true,
		TLSClientConfig: &tls.Config{RootCAs: trusted, ServerName: "node.test"}}}
	var page []byte
	var proto string
	for deadline := time.Now().Add(10 * time.Second); ; {
		resp, err := browser.Get("https://127.0.0.1:" + itoa(p.VLESS.Port) + "/")
		if err == nil {
			page, _ = io.ReadAll(resp.Body)
			proto = resp.Proto
			_ = resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("browser visit to REALITY port: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if string(page) != "<h1>node.test home</h1>" || proto != "HTTP/2.0" {
		t.Fatalf("REALITY fallback page %q over %s", page, proto)
	}

	// 测试证书充当受信根证书，模拟公共 CA；生产环境使用系统根证书且拒绝自签名证书。
	if _, err := buildEndpoints(Config{Listen: trojan.Addr().String(), Certificate: cert, PrivateKey: key}, &p, nil); err == nil {
		t.Fatal("self-signed certificate accepted with system roots")
	}
	roots := trusted
	report, err := buildEndpoints(Config{Listen: trojan.Addr().String(), Certificate: cert, PrivateKey: key}, &p, roots)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Endpoints) != 4 || report.Endpoints[1].ServerName != "node.test" || report.Endpoints[0].RealityPublicKey == "" {
		t.Fatalf("endpoints %+v", report.Endpoints)
	}
	node := uuid(t)
	rows := make([]db.VisibleEndpointsRow, 0, len(report.Endpoints))
	for _, e := range report.Endpoints {
		row := db.VisibleEndpointsRow{NodeID: node, Protocol: e.Protocol, Host: "127.0.0.1", Port: e.Port, ServerName: e.ServerName,
			Flow: e.Flow, ObfsPassword: e.ObfsPassword}
		if e.Protocol == "vless_reality" {
			row.RealityPublicKey = pgtype.Text{String: e.RealityPublicKey, Valid: true}
			row.RealityShortID = pgtype.Text{String: e.RealityShortID, Valid: true}
		}
		rows = append(rows, row)
	}
	nodesRow := []db.VisibleNodesRow{{ID: node, Name: "test"}}
	clash, ok := subscription.Export(nodesRow, rows, f.cred, "clash")
	if !ok || !strings.Contains(string(clash.Body), "reality-opts:") || strings.Contains(string(clash.Body), "skip-cert-verify") ||
		strings.Contains(string(clash.Body), "fingerprint: \"") {
		t.Fatalf("clash profile:\n%s", clash.Body)
	}
	if surge, ok := subscription.Export(nodesRow, rows, f.cred, "surge"); !ok || strings.Contains(string(surge.Body), "skip-cert-verify") ||
		strings.Count(string(surge.Body), "= trojan,") != 1 {
		t.Fatalf("surge profile:\n%s", surge.Body)
	}

	run := func(name string, mutate func(map[string]any)) map[string]string {
		profile, ok := subscription.Export(nodesRow, rows, f.cred, "sing-box")
		if !ok || strings.Contains(string(profile.Body), "insecure") {
			t.Fatalf("sing-box profile: %s", profile.Body)
		}
		var cfg map[string]any
		if err := json.Unmarshal(profile.Body, &cfg); err != nil {
			t.Fatal(err)
		}
		// 保留导出的出站，入站改为每个代理项一个本地 SOCKS5，便于逐个协议验证。
		addrs := map[string]string{}
		var inbounds, rules []any
		for _, raw := range cfg["outbounds"].([]any) {
			o := raw.(map[string]any)
			if o["type"] == "selector" {
				continue
			}
			mutate(o)
			port := freePort(t, "tcp")
			tag := o["tag"].(string)
			inbounds = append(inbounds, map[string]any{"type": "socks", "tag": "in " + tag, "listen": "127.0.0.1", "listen_port": port})
			rules = append(rules, map[string]any{"inbound": []string{"in " + tag}, "outbound": tag})
			addrs[o["type"].(string)] = net.JoinHostPort("127.0.0.1", itoa(port))
		}
		cfg["inbounds"], cfg["route"], cfg["log"] = inbounds, map[string]any{"rules": rules, "final": "DTROS"}, map[string]any{"disabled": true}
		path := filepath.Join(f.dir, name+".json")
		writeJSON(t, path, cfg)
		if out, err := exec.Command(bin, "check", "-c", path).CombinedOutput(); err != nil {
			t.Fatalf("exported profile rejected by sing-box check: %s", out)
		}
		cmd := exec.Command(bin, "run", "-c", path)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		for _, a := range addrs {
			waitTCP(t, a)
		}
		return addrs
	}
	// 仅测试中向客户端加入测试根证书，相当于公共 CA 已被系统信任。
	good := run("exported", func(o map[string]any) {
		if tlsConfig, ok := o["tls"].(map[string]any); ok && tlsConfig["reality"] == nil {
			tlsConfig["certificate_path"] = cert
		}
	})
	for _, typ := range []string{"vless", "hysteria2", "anytls", "trojan"} {
		deadline := time.Now().Add(10 * time.Second)
		for socksEcho(good[typ], f.target, "via-"+typ) != "via-"+typ {
			if time.Now().After(deadline) {
				t.Fatalf("exported %s profile did not relay", typ)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	// 导出配置的 UDP：四种协议经 SOCKS5 UDP 关联回显（Trojan 为 CMD 3 帧）。
	for _, typ := range []string{"vless", "hysteria2", "anytls", "trojan"} {
		ctrl, relay, code := socksUDP(good[typ], "", "")
		if code != 0 {
			t.Fatalf("%s udp associate code %d", typ, code)
		}
		peer := dialRelay(t, relay)
		got := ""
		for i := 0; i < 5 && got == ""; i++ {
			got = peer.exchange(udpTarget, "u-"+typ, 2*time.Second)
		}
		_ = ctrl.Close()
		if got != "u-"+typ {
			t.Errorf("exported %s profile udp = %q", typ, got)
		}
	}
	// 设备限额 1：保持一个来自 127.0.0.1 的连接，另一来源地址 127.0.0.2 的连接在一个轮询周期内被关闭，原连接不受影响。
	held := socksHold(good["vless"], f.target)
	if held == nil {
		t.Fatal("cannot hold first device")
	}
	defer func() { _ = held.Close() }()
	second := run("second-device", func(o map[string]any) {
		o["inet4_bind_address"] = "127.0.0.2"
		if tlsConfig, ok := o["tls"].(map[string]any); ok && tlsConfig["reality"] == nil {
			tlsConfig["certificate_path"] = cert
		}
	})
	for _, typ := range []string{"vless", "hysteria2", "anytls"} {
		if extra := socksHold(second[typ], f.target); extra != nil {
			if !closedWithin(extra, 5*time.Second) {
				t.Errorf("%s: second device kept beyond device_limit", typ)
			}
			_ = extra.Close()
		}
	}
	if got := roundTrip(t, held, nil, "same"); got != "same" {
		t.Fatalf("first device disturbed: %q", got)
	}
	// 第一台设备断开后第二台可用，证明上面的拒绝来自限额而非客户端配置错误。
	_ = held.Close()
	deadline := time.Now().Add(10 * time.Second)
	for socksEcho(second["vless"], f.target, "next") != "next" {
		if time.Now().After(deadline) {
			t.Fatal("second device not admitted after first left")
		}
		time.Sleep(200 * time.Millisecond)
	}
	untrusted := run("untrusted", func(map[string]any) {})
	for _, typ := range []string{"hysteria2", "anytls", "trojan"} {
		if socksEcho(untrusted[typ], f.target, "x") != "" {
			t.Errorf("%s relayed without verifying the certificate", typ)
		}
	}
}
