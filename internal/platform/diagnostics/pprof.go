// Package diagnostics 提供受控的性能诊断监听。只在显式配置回环地址时启动，与业务路由完全分离。
package diagnostics

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"net/url"
	"strconv"
	"time"
)

// Handler 返回只包含 pprof 端点的独立路由，不使用 http.DefaultServeMux。
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", http.NotFound)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	return guarded(mux)
}

// 标准库的采样时长会影响写截止时间，须在交给 pprof 前限制，包含增量堆和协程快照。
func guarded(next http.Handler) http.Handler {
	busy := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "localhost" && !net.ParseIP(host).IsLoopback() || r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		args, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || !validSeconds(args["seconds"]) {
			http.Error(w, "invalid query", http.StatusBadRequest)
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
			next.ServeHTTP(w, r)
		default:
			http.Error(w, "busy", http.StatusTooManyRequests)
		}
	})
}

func validSeconds(values []string) bool {
	if len(values) == 0 {
		return true
	}
	if len(values) != 1 {
		return false
	}
	n, err := strconv.ParseUint(values[0], 10, 8)
	return err == nil && n > 0 && n <= 60
}

// Start 在 address 上启动诊断监听，address 为空时不做任何事。返回的函数用于关闭。
// 地址的回环校验由配置层完成，这里再次核对实际监听地址，防止解析结果落到非回环接口。
func Start(log *slog.Logger, address string) (func(context.Context) error, error) {
	if address == "" {
		return func(context.Context) error { return nil }, nil
	}
	ln, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	if tcp, ok := ln.Addr().(*net.TCPAddr); !ok || !tcp.IP.IsLoopback() {
		_ = ln.Close()
		return nil, errors.New("pprof listener is not loopback")
	}
	// profile 与 trace 允许最长 60 秒采样，写超时留出余量。
	srv := &http.Server{Handler: Handler(), ReadHeaderTimeout: 4 * time.Second, WriteTimeout: 70 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("pprof listener stopped")
		}
	}()
	log.Info("pprof listening", "address", ln.Addr().String())
	return func(ctx context.Context) error {
		drain, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(drain); err != nil {
			return srv.Close()
		}
		return nil
	}, nil
}
