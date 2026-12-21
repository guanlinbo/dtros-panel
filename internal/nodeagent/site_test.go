package nodeagent

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSiteHandler(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("home"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "blog"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "blog", "index.html"), []byte("blog"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "empty"), 0o755)
	secret := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(secret, []byte("token"), 0o600)
	_ = os.Symlink(secret, filepath.Join(dir, "link"))
	h := siteHandler(dir)
	for _, c := range []struct {
		method, path string
		code         int
		body         string
	}{
		{"GET", "/", 200, "home"},
		{"HEAD", "/index.html", 200, ""},
		{"GET", "/blog/", 200, "blog"},
		{"GET", "/blog", 301, ""},
		{"GET", "/empty/", 404, ""},
		{"GET", "/../../etc/passwd", 404, ""},
		{"GET", "/link", 404, ""},
		{"POST", "/", 405, ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
		if w.Code != c.code || (c.body != "" && w.Body.String() != c.body) {
			t.Errorf("%s %s = %d %q", c.method, c.path, w.Code, w.Body.String())
		}
	}
	if w := httptest.NewRecorder(); true {
		siteHandler(filepath.Join(dir, "missing")).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("missing dir = %d", w.Code)
		}
	}
}

func TestTrojanFallback(t *testing.T) {
	f := setup(t, nil)
	site := filepath.Join(f.dir, "site")
	_ = os.MkdirAll(site, 0o755)
	_ = os.WriteFile(filepath.Join(site, "index.html"), []byte("fallback home"), 0o644)
	f.agent.site = newFallback(site)
	defer f.agent.site.shutdown()
	addr, _, stop := f.start(t)
	defer stop()
	insecure := &tls.Config{InsecureSkipVerify: true, ServerName: "node.test"}

	// 浏览器访问 Trojan 端口得到自有网站。
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: insecure}}
	resp, err := client.Get("https://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "fallback home" {
		t.Fatalf("fallback page %d %q", resp.StatusCode, body)
	}

	// 错误的 Trojan 摘要：按普通网站处理，返回 HTTP 400，而不是直接断开。
	c, err := tls.Dial("tcp", addr, insecure)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.Write(trojanHeader(credential(), f.target))
	reply, _ := io.ReadAll(io.LimitReader(c, 64))
	_ = c.Close()
	if !strings.HasPrefix(string(reply), "HTTP/1.1 400") {
		t.Fatalf("wrong key reply %q", reply)
	}

	// 有效 Trojan 请求照常转发。
	good, err := tls.Dial("tcp", addr, insecure)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = good.Close() }()
	if got := roundTrip(t, good, trojanHeader(f.cred, f.target), "ok"); got != "ok" {
		t.Fatalf("trojan relay with fallback = %q", got)
	}
}

func TestFallbackLifecycleAndTrojanKey(t *testing.T) {
	f := setup(t, nil)
	fb := newFallback(t.TempDir())
	if fb.Addr() == nil {
		t.Fatal("fallback listener has no address")
	}
	fb.shutdown()
	if _, err := fb.Accept(); err == nil {
		t.Fatal("closed fallback accepted a connection")
	}
	server, client := net.Pipe()
	defer func() { _ = client.Close() }()
	done := make(chan struct{})
	go func() { fb.serve(context.Background(), server, server); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serve blocked after shutdown")
	}
	_ = server.Close()
	if err := f.agent.syncConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	key := hex.EncodeToString(sha224(f.cred))
	for name, in := range map[string]string{
		"short":       key[:10],
		"no crlf":     key + "xx",
		"unknown key": hex.EncodeToString(sha224(credential())) + "\r\n",
		"http":        "GET / HTTP/1.1\r\n",
	} {
		if f.agent.trojanKey(bufio.NewReader(strings.NewReader(in))) {
			t.Errorf("%s detected as trojan", name)
		}
	}
	if !f.agent.trojanKey(bufio.NewReader(strings.NewReader(key + "\r\n\x01"))) {
		t.Error("valid trojan key not detected")
	}
}

func sha224(s string) []byte {
	sum := sha256.Sum224([]byte(s))
	return sum[:]
}
