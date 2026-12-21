package nodeagent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runConfig 基于夹具生成 Run 使用的配置，证书以测试根证书受信。
func runConfig(t *testing.T, f *fixture) Config {
	t.Helper()
	cert, key := certificate(t, f.dir)
	pem, _ := os.ReadFile(cert)
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)
	c := f.agent.cfg
	c.Certificate, c.PrivateKey, c.Host, c.roots = cert, key, "node.test", roots
	return c
}

// startRun 在后台运行 Run，等待端点上报后返回停止函数。
func startRun(t *testing.T, f *fixture, c Config) func() error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, c) }()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		f.panel.mu.Lock()
		n := len(f.panel.endpoints)
		f.panel.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case err := <-done:
			cancel()
			t.Fatalf("Run exited early: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("endpoints not reported")
		}
	}
	return func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(15 * time.Second):
			return context.DeadlineExceeded
		}
	}
}

func TestRunTrojanOnly(t *testing.T) {
	f := setup(t, nil)
	c := runConfig(t, f)
	c.Listen = net.JoinHostPort("127.0.0.1", itoa(freePort(t, "tcp")))
	stop := startRun(t, f, c)
	f.panel.mu.Lock()
	report := f.panel.endpoints[0]
	f.panel.mu.Unlock()
	if report.Host != "node.test" || len(report.Endpoints) != 1 || report.Endpoints[0].Protocol != "trojan" || report.Endpoints[0].ServerName != "node.test" {
		t.Fatalf("report %+v", report)
	}
	pem, _ := os.ReadFile(c.Certificate)
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)
	conn, err := tls.Dial("tcp", c.Listen, &tls.Config{RootCAs: roots, ServerName: "node.test"})
	if err != nil {
		t.Fatalf("trojan TLS with trusted certificate: %v", err)
	}
	_ = conn.Close()
	if err := stop(); err != nil {
		t.Fatal(err)
	}
}

func TestRunRejectsInvalidSetup(t *testing.T) {
	f := setup(t, nil)
	good := runConfig(t, f)
	for name, mutate := range map[string]func(*Config){
		"no protocol":      func(c *Config) {},
		"sing-box only":    func(c *Config) { c.SingBox = "/bin/true" },
		"protocols only":   func(c *Config) { c.ProtocolsFile = filepath.Join(f.dir, "p.json") },
		"untrusted":        func(c *Config) { c.Listen = "127.0.0.1:" + itoa(freePort(t, "tcp")); c.roots = nil },
		"private host":     func(c *Config) { c.Listen = "127.0.0.1:" + itoa(freePort(t, "tcp")); c.Host = "10.0.0.1" },
		"bad listen":       func(c *Config) { c.Listen = "127.0.0.1" },
		"missing site key": func(c *Config) { c.SiteListen = "127.0.0.1:0"; c.PrivateKey = filepath.Join(f.dir, "none") },
	} {
		c := good
		mutate(&c)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := Run(ctx, c); err == nil {
			t.Errorf("%s: Run accepted invalid setup", name)
		}
		cancel()
	}
}

// TestRunSingBox 以真实 sing-box 运行完整节点：自有网站作 REALITY 回落，上报三种端点，面板拒收后重报。
func TestRunSingBox(t *testing.T) {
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
	f.panel.rejectEndpoints = true
	c := runConfig(t, f)
	site := filepath.Join(f.dir, "site")
	_ = os.MkdirAll(site, 0o755)
	_ = os.WriteFile(filepath.Join(site, "index.html"), []byte("own site"), 0o644)
	sitePort, vless, anytls := freePort(t, "tcp"), freePort(t, "tcp"), freePort(t, "tcp")
	c.SiteListen, c.SiteDir = net.JoinHostPort("127.0.0.1", itoa(sitePort)), site
	c.SingBox, c.ProtocolsFile = bin, filepath.Join(f.dir, "protocols.json")
	writeJSON(t, c.ProtocolsFile, map[string]any{
		"vless_reality": map[string]any{"listen": "127.0.0.1", "port": vless, "server_name": "node.test", "handshake_server": "127.0.0.1",
			"handshake_port": sitePort, "private_key": private, "short_ids": []string{"0123abcd"}},
		"hysteria2": map[string]any{"listen": "127.0.0.1", "port": freePort(t, "udp")},
		"anytls":    map[string]any{"listen": "127.0.0.1", "port": anytls},
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, c) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitTCP(t, net.JoinHostPort("127.0.0.1", itoa(vless)))
	// 面板拒收时下次同步重报；改为接收后应收到三种端点。
	time.Sleep(500 * time.Millisecond)
	f.panel.mu.Lock()
	f.panel.rejectEndpoints = false
	f.panel.mu.Unlock()
	pem, _ := os.ReadFile(c.Certificate)
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "node.test"}}}
	var page string
	for deadline := time.Now().Add(15 * time.Second); page == ""; time.Sleep(200 * time.Millisecond) {
		if resp, err := client.Get("https://127.0.0.1:" + itoa(vless) + "/"); err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			page = string(b)
		}
		if time.Now().After(deadline) {
			t.Fatal("REALITY port does not fall back to own site")
		}
	}
	if page != "own site" {
		t.Fatalf("fallback page %q", page)
	}
	// Run 自己的 agent 会在周期同步中上报；等待最多 25 秒（同步间隔约 15 秒）。
	for deadline := time.Now().Add(25 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		f.panel.mu.Lock()
		var protocols int
		if n := len(f.panel.endpoints); n > 0 {
			protocols = len(f.panel.endpoints[n-1].Endpoints)
		}
		f.panel.mu.Unlock()
		if protocols == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("endpoints not re-reported after panel accepted them")
		}
	}
}
