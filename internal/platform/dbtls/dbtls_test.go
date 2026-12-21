package dbtls

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func options(t *testing.T) Options {
	t.Helper()
	root := t.TempDir()
	o := Options{CADir: filepath.Join(root, "ca"), ServerDir: filepath.Join(root, "tls"), TrustDir: filepath.Join(root, "trust"),
		Hosts: []string{"postgres", "localhost", "127.0.0.1"}, UID: -1, GID: -1}
	for _, d := range []string{o.CADir, o.ServerDir, o.TrustDir} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

func ensure(t *testing.T, o Options) Result {
	t.Helper()
	r, err := Ensure(o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

// handshake 用签发的服务端证书与信任文件在内存中完成一次 TLS 1.3 握手，客户端校验 serverName。
func handshake(t *testing.T, o Options, serverName string) error {
	t.Helper()
	pair, err := tls.LoadX509KeyPair(filepath.Join(o.ServerDir, "server.crt"), filepath.Join(o.ServerDir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	trust, err := os.ReadFile(filepath.Join(o.TrustDir, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(trust) {
		t.Fatal("trust file holds no certificate")
	}
	// 回环 TCP 由内核缓冲，握手失败一方发送告警时不会与对端写入互相阻塞（net.Pipe 无缓冲会死锁）。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		s := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13})
		_ = s.SetDeadline(time.Now().Add(10 * time.Second))
		_ = s.Handshake()
		_ = s.Close()
	}()
	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c := tls.Client(conn, &tls.Config{RootCAs: roots, ServerName: serverName, MinVersion: tls.VersionTLS13})
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	err = c.Handshake()
	_ = c.Close()
	<-done
	return err
}

func TestEnsureIssuesAndVerifies(t *testing.T) {
	o := options(t)
	r := ensure(t, o)
	if !r.CAIssued || !r.ServerIssued || r.CAFingerprint == "" || r.ServerFingerprint == "" {
		t.Fatalf("first run: %+v", r)
	}
	if got := time.Until(r.ServerExpires); got < 396*24*time.Hour || got > 398*24*time.Hour {
		t.Fatalf("server lifetime %v", got)
	}
	if mode(t, filepath.Join(o.CADir, "ca.key")) != 0o600 || mode(t, filepath.Join(o.ServerDir, "server.key")) != 0o600 || mode(t, filepath.Join(o.TrustDir, "ca.crt")) != 0o644 {
		t.Fatal("unexpected file modes")
	}
	// 信任目录与服务端目录都不含 CA 私钥。
	for _, d := range []string{o.ServerDir, o.TrustDir} {
		if _, err := os.Stat(filepath.Join(d, "ca.key")); !os.IsNotExist(err) {
			t.Fatalf("CA key leaked into %s", d)
		}
	}
	for _, name := range []string{"postgres", "localhost", "127.0.0.1"} {
		if err := handshake(t, o, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := handshake(t, o, "attacker.example"); err == nil {
		t.Fatal("hostname mismatch accepted")
	}

	// 再次运行不重签。
	again := ensure(t, o)
	if again.CAIssued || again.ServerIssued || again.ServerFingerprint != r.ServerFingerprint || again.CAFingerprint != r.CAFingerprint {
		t.Fatalf("idempotent run changed certificates: %+v", again)
	}
	// -rotate 只重签服务端证书，CA 与信任文件不变，旧信任仍可校验。
	o.Rotate = true
	rotated := ensure(t, o)
	if rotated.CAIssued || !rotated.ServerIssued || rotated.ServerFingerprint == r.ServerFingerprint || rotated.CAFingerprint != r.CAFingerprint {
		t.Fatalf("rotate: %+v", rotated)
	}
	if err := handshake(t, o, "postgres"); err != nil {
		t.Fatal(err)
	}
	// 不留临时文件。
	for _, d := range []string{o.CADir, o.ServerDir, o.TrustDir} {
		matches, _ := filepath.Glob(filepath.Join(d, ".tmp-*"))
		if len(matches) != 0 {
			t.Fatalf("temporary files left: %v", matches)
		}
	}
}

func TestEnsureReissues(t *testing.T) {
	o := options(t)
	first := ensure(t, o)

	// 主机名变化时重签。
	o.Hosts = []string{"db.internal", "postgres"}
	hosts := ensure(t, o)
	if hosts.CAIssued || !hosts.ServerIssued {
		t.Fatalf("host change: %+v", hosts)
	}
	if err := handshake(t, o, "db.internal"); err != nil {
		t.Fatal(err)
	}
	if err := handshake(t, o, "127.0.0.1"); err == nil {
		t.Fatal("removed IP SAN still accepted")
	}

	// 临近到期时重签。
	o.Now = func() time.Time { return time.Now().Add(380 * 24 * time.Hour) }
	if r := ensure(t, o); r.CAIssued || !r.ServerIssued {
		t.Fatalf("near expiry: %+v", r)
	}
	o.Now = nil

	// 服务端私钥缺失时重签。
	if err := os.Remove(filepath.Join(o.ServerDir, "server.key")); err != nil {
		t.Fatal(err)
	}
	if r := ensure(t, o); !r.ServerIssued {
		t.Fatal("missing key not reissued")
	}

	// CA 私钥损坏时新建 CA，服务端证书与信任文件随之更新，旧信任不再匹配。
	if err := os.WriteFile(filepath.Join(o.CADir, "ca.key"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := ensure(t, o)
	if !r.CAIssued || !r.ServerIssued || r.CAFingerprint == first.CAFingerprint {
		t.Fatalf("corrupt CA: %+v", r)
	}
	if err := handshake(t, o, "postgres"); err != nil {
		t.Fatal(err)
	}

	// 服务端证书由其他 CA 签发时重签。
	other := options(t)
	ensure(t, other)
	raw, err := os.ReadFile(filepath.Join(other.ServerDir, "server.crt"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(o.ServerDir, "server.crt"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if r := ensure(t, o); r.CAIssued || !r.ServerIssued {
		t.Fatalf("foreign server certificate kept: %+v", r)
	}
}

func TestEnsureRejects(t *testing.T) {
	if _, err := Ensure(Options{CADir: "a", ServerDir: "b", TrustDir: "c"}); err == nil {
		t.Fatal("empty host list accepted")
	}
	o := options(t)
	o.CADir = filepath.Join(o.CADir, "missing")
	if _, err := Ensure(o); err == nil {
		t.Fatal("unwritable CA directory accepted")
	}
	// 非证书内容不被当作证书。
	p := filepath.Join(t.TempDir(), "x.crt")
	if err := os.WriteFile(p, []byte("-----BEGIN PRIVATE KEY-----\nAA==\n-----END PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCert(p); err == nil {
		t.Fatal("private key parsed as certificate")
	}
}
