package nodeagent

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewAgentRejectsInvalidConfig(t *testing.T) {
	f := setup(t, nil)
	good := f.agent.cfg
	badToken := filepath.Join(f.dir, "bad-token")
	_ = os.WriteFile(badToken, []byte("not-a-token"), 0o600)
	for name, mutate := range map[string]func(*Config){
		"plain http panel": func(c *Config) { c.Panel = "http://panel.example.com" },
		"panel with path":  func(c *Config) { c.Panel = "https://panel.example.com/x" },
		"capacity":         func(c *Config) { c.Capacity = 0 },
		"no ports":         func(c *Config) { c.Ports = map[uint16]bool{} },
		"no state dir":     func(c *Config) { c.StateDir = "" },
		"missing token":    func(c *Config) { c.TokenFile = filepath.Join(f.dir, "none") },
		"invalid token":    func(c *Config) { c.TokenFile = badToken },
		"missing country":  func(c *Config) { c.CountryFile = filepath.Join(f.dir, "none.csv") },
	} {
		c := good
		mutate(&c)
		if _, err := newAgent(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// ipOnlyCertificate 生成只含 IP 名称的证书，节点必须拒绝。
func ipOnlyCertificate(t *testing.T, dir string) (string, string) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "ip"}, IPAddresses: []net.IP{net.IPv4(203, 0, 113, 7)},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	pk, _ := x509.MarshalECPrivateKey(key)
	cert, keyPath := filepath.Join(dir, "ip.pem"), filepath.Join(dir, "ip.key")
	_ = os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	_ = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: pk}), 0o600)
	return cert, keyPath
}

func TestServerNameAndRealityKey(t *testing.T) {
	dir := t.TempDir()
	cert, key := certificate(t, dir)
	raw, _ := os.ReadFile(cert)
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(raw)
	if name, err := serverName(cert, key, "", roots); err != nil || name != "node.test" {
		t.Fatalf("default name = %q, %v", name, err)
	}
	if name, err := serverName(cert, key, "other.test", roots); err != nil || name != "node.test" {
		t.Fatalf("mismatched host should fall back to certificate name: %q, %v", name, err)
	}
	if _, err := serverName(filepath.Join(dir, "none"), key, "", roots); err == nil {
		t.Error("missing certificate accepted")
	}
	ipCert, ipKey := ipOnlyCertificate(t, dir)
	if _, err := serverName(ipCert, ipKey, "", nil); err == nil {
		t.Error("IP-only certificate accepted")
	}
	for _, bad := range []string{"", "!!", "AAAA"} {
		if _, err := realityPublicKey(bad); err == nil {
			t.Errorf("reality key %q accepted", bad)
		}
	}
	if _, err := listenPort("127.0.0.1:0"); err == nil {
		t.Error("zero listen port accepted")
	}
}

func TestCertReloader(t *testing.T) {
	dir := t.TempDir()
	cert, key := certificate(t, dir)
	r := &certReloader{certFile: cert, keyFile: key}
	first, err := r.get(nil)
	if err != nil {
		t.Fatal(err)
	}
	// 写入半个文件：保留旧证书。
	_ = os.WriteFile(cert, []byte("-----BEGIN CERTIFICATE-----\n"), 0o600)
	r.checked = time.Time{}
	if c, err := r.get(nil); err != nil || c != first {
		t.Fatal("partial certificate replaced the old one")
	}
	_ = os.Remove(cert)
	r.checked = time.Time{}
	if c, err := r.get(nil); err != nil || c != first {
		t.Fatal("removed certificate dropped the old one")
	}
	certificate(t, dir)
	// 文件系统时间戳精度可能很粗，显式推后修改时间，模拟真实续期间隔。
	later := time.Now().Add(time.Minute)
	_ = os.Chtimes(cert, later, later)
	r.checked = time.Time{}
	if c, err := r.get(nil); err != nil || bytes.Equal(c.Certificate[0], first.Certificate[0]) {
		t.Fatal("renewed certificate not loaded")
	}
	if _, err := (&certReloader{certFile: filepath.Join(dir, "none"), keyFile: key}).get(nil); err == nil {
		t.Error("missing certificate accepted on first load")
	}
}

func TestParseDatagramAndSocksAuth(t *testing.T) {
	for _, bad := range [][]byte{nil, {0, 0, 1, 1, 1, 2, 3, 4, 0, 80}, {0, 1, 0, 1}, {0, 0, 0, 9, 1}} {
		if _, _, err := parseDatagram(bad); err == nil {
			t.Errorf("datagram %v accepted", bad)
		}
	}
	f := setup(t, nil)
	for name, in := range map[string][]byte{
		"empty":       {},
		"version":     {4, 1, 2},
		"no methods":  {5, 0},
		"no userpass": {5, 1, 0},
		"sub version": {5, 1, 2, 2, 1, 'a', 1, 'b'},
		"empty user":  {5, 1, 2, 1, 0},
		"bad id":      append([]byte{5, 1, 2, 1, 3, 'a', 'b', 'c', 1}, 'x'),
	} {
		var out bytes.Buffer
		if _, ok := f.agent.socksAuth(bytes.NewReader(in), &out); ok {
			t.Errorf("%s authenticated", name)
		}
	}
}

func TestSingBoxCheckFailure(t *testing.T) {
	dir := t.TempDir()
	b := &singBox{bin: "/bin/false", dir: dir}
	if err := b.check(context.Background(), []byte("{}")); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("check with failing binary = %v", err)
	}
	if _, err := singBoxVersion(context.Background(), "relative/sing-box"); err == nil {
		t.Error("relative sing-box path accepted")
	}
	if _, err := singBoxVersion(context.Background(), "/bin/false"); err == nil {
		t.Error("failing version command accepted")
	}
}

func TestSyncConfigRejectsForeignNode(t *testing.T) {
	f := setup(t, nil)
	if err := f.agent.syncConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.panel.mu.Lock()
	f.panel.config.NodeID = uuid(t)
	f.panel.mu.Unlock()
	if err := f.agent.syncConfig(t.Context()); err == nil {
		t.Fatal("snapshot for another node accepted")
	}
	f.agent.mu.Lock()
	live := f.agent.live
	f.agent.mu.Unlock()
	if live != nil {
		t.Fatal("foreign snapshot kept the old grants")
	}
}

func TestOpenRejections(t *testing.T) {
	f := setup(t, nil)
	if err := f.agent.syncConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	key := sha256.Sum224([]byte(f.cred))
	base := request{key: key, addr: f.target.Addr(), port: f.target.Port()}
	unlisted := base
	unlisted.port = f.target.Port() + 1
	unknown := base
	unknown.key = sha256.Sum224([]byte(credential()))
	named := base
	named.host = "fails.example"
	for name, req := range map[string]request{"unlisted port": unlisted, "unknown key": unknown, "lookup failure": named} {
		if name == "lookup failure" {
			f.agent.resolve = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
		}
		if s, ok := f.agent.open(t.Context(), req); ok {
			s.cancel()
			t.Errorf("%s opened", name)
		}
	}
	// 拨号失败不登记连接。用已取消的上下文让拨号确定失败（WSL 回环可能接受已关闭端口）。
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if s, ok := f.agent.open(canceled, base); ok {
		s.cancel()
		t.Fatal("failed dial opened")
	}
	if n := len(f.agent.active); n != 0 {
		t.Fatalf("%d streams left registered", n)
	}
}

// TestTrojanUDPFrames 发送畸形帧，关联结束并注销，不残留流。
func TestTrojanUDPFrames(t *testing.T) {
	f := setup(t, nil)
	if err := f.agent.syncConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	key := sha256.Sum224([]byte(f.cred))
	for name, frame := range map[string][]byte{
		"bad atyp":  {9, 1, 2, 3, 4, 0, 53, 0, 1, '\r', '\n', 'x'},
		"no crlf":   {1, 127, 0, 0, 1, 0, 53, 0, 1, 'x', 'x', 'x'},
		"oversize":  {1, 127, 0, 0, 1, 0, 53, 0xff, 0xff, '\r', '\n'},
		"truncated": {1, 127, 0, 0, 1, 0, 53, 0, 9, '\r', '\n', 'x'},
	} {
		server, client := net.Pipe()
		done := make(chan struct{})
		go func() {
			f.agent.trojanUDP(t.Context(), server, server, key, netip.MustParseAddr("192.0.2.1"))
			close(done)
		}()
		_, _ = client.Write(frame)
		_ = client.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: association did not end", name)
		}
	}
	// 未知订阅不建立关联。
	server, client := net.Pipe()
	defer func() { _ = client.Close() }()
	f.agent.trojanUDP(t.Context(), server, server, sha256.Sum224([]byte(credential())), netip.Addr{})
	f.agent.mu.Lock()
	n := len(f.agent.active)
	f.agent.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d streams left registered", n)
	}
}

func TestSingBoxHelpers(t *testing.T) {
	if orDefault("", "x") != "x" || orDefault("y", "x") != "y" {
		t.Fatal("orDefault")
	}
}
