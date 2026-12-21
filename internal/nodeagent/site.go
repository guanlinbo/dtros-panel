package nodeagent

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 节点自有网站：以节点域名的真实证书在回环地址提供静态网站，作为 REALITY 的握手目标。
// 未携带有效 REALITY 认证的连接（浏览器、主动探测）被原样转发到这里，看到的是该域名的正常网站与真实证书。

// certReloader 在证书文件变化后重新加载（每 5 秒最多检查一次），证书续期后无需重启。
type certReloader struct {
	certFile, keyFile string

	mu      sync.Mutex
	cert    *tls.Certificate
	stamp   time.Time
	checked time.Time
}

func (r *certReloader) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cert != nil && time.Since(r.checked) < 5*time.Second {
		return r.cert, nil
	}
	r.checked = time.Now()
	info, err := os.Stat(r.certFile)
	if err != nil {
		if r.cert != nil {
			return r.cert, nil
		}
		return nil, err
	}
	if r.cert != nil && info.ModTime().Equal(r.stamp) {
		return r.cert, nil
	}
	pair, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		// 续期写入过程中可能读到半个文件，保留旧证书，下次检查再试。
		if r.cert != nil {
			return r.cert, nil
		}
		return nil, err
	}
	r.cert, r.stamp = &pair, info.ModTime()
	return r.cert, nil
}

// siteHandler 只提供目录中的静态文件，不列目录、不跟随符号链接到目录外。
func siteHandler(dir string) http.Handler {
	root, err := os.OpenRoot(dir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		name := path.Clean("/" + r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/") {
			name = path.Join(name, "index.html")
		}
		f, openErr := root.Open(strings.TrimPrefix(filepath.FromSlash(name), string(filepath.Separator)))
		if openErr != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = f.Close() }()
		info, statErr := f.Stat()
		if statErr != nil || info.IsDir() {
			if statErr == nil && info.IsDir() && !strings.HasSuffix(r.URL.Path, "/") {
				http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
				return
			}
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	})
}

// startSite 在 listen 上提供 HTTPS 网站，ctx 结束时关闭。返回前完成监听，供 REALITY 立即使用。
func startSite(ctx context.Context, listen, dir, certFile, keyFile string) (func(), error) {
	reload := &certReloader{certFile: certFile, keyFile: keyFile}
	if _, err := reload.get(nil); err != nil {
		return nil, errors.New("cannot load site certificate")
	}
	l, err := net.Listen("tcp", listen)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{
		Handler:           siteHandler(dir),
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: reload.get, NextProtos: []string{"h2", "http/1.1"}},
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	// 网站访问日志含访客地址，不记录。
	srv.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.ServeTLS(l, "", "")
	}()
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	return func() {
		stop()
		_ = srv.Close()
		<-done
	}, nil
}

// fallback 把不是有效 Trojan 请求的连接交给进程内的自有网站（明文 HTTP，TLS 已由 Trojan 监听终结），
// 浏览器和主动探测在 Trojan 端口看到与 443 相同的网站。
type fallback struct {
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
	srv  *http.Server
}

func newFallback(dir string) *fallback {
	f := &fallback{ch: make(chan net.Conn), done: make(chan struct{})}
	f.srv = &http.Server{Handler: siteHandler(dir), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second,
		ErrorLog: slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)}
	go func() { _ = f.srv.Serve(f) }()
	return f
}

func (f *fallback) Accept() (net.Conn, error) {
	select {
	case c := <-f.ch:
		return c, nil
	case <-f.done:
		return nil, net.ErrClosed
	}
}

func (f *fallback) Close() error {
	f.once.Do(func() { close(f.done) })
	return nil
}

func (f *fallback) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func (f *fallback) shutdown() {
	_ = f.Close()
	_ = f.srv.Close()
}

// replayConn 先读出已缓冲的字节再读底层连接，关闭时通知交接方。
type replayConn struct {
	net.Conn
	r      io.Reader
	closed chan struct{}
	once   sync.Once
}

func (c *replayConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c *replayConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// serve 交出连接并等待网站处理完毕，调用方在返回后关闭底层连接。
func (f *fallback) serve(ctx context.Context, conn net.Conn, r io.Reader) {
	_ = conn.SetDeadline(time.Time{})
	c := &replayConn{Conn: conn, r: r, closed: make(chan struct{})}
	select {
	case f.ch <- c:
	case <-f.done:
		return
	case <-ctx.Done():
		return
	}
	select {
	case <-c.closed:
	case <-ctx.Done():
	}
}
