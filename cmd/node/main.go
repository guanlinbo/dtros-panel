// Command node runs the DTROS subscription node.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"dtros.panel/backend/internal/nodeagent"
)

func env(name, fallback string) string {
	if v := os.Getenv("DTROS_NODE_" + name); v != "" {
		return v
	}
	return fallback
}

func fail(msg string, err error) {
	if err != nil {
		slog.Error(msg, "error", err)
	} else {
		slog.Error(msg)
	}
	os.Exit(1)
}

// 子命令供安装脚本使用：enroll 用 DTROS_NODE_TOKEN 换发令牌。
// 令牌只从环境变量读取，不出现在进程参数中。
func subcommand(ctx context.Context, args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "enroll":
		if err := nodeagent.Enroll(ctx, env("PANEL", ""), os.Getenv("DTROS_NODE_TOKEN"), env("TOKEN_FILE", "/etc/dtros-node/token")); err != nil {
			fail("节点注册失败", err)
		}
		slog.Info("节点令牌已换发并写入令牌文件，安装命令中的令牌已失效")
	default:
		fail("未知子命令", nil)
	}
	return true
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if subcommand(ctx, os.Args[1:]) {
		return
	}
	c := nodeagent.Config{
		Panel: env("PANEL", ""), Listen: env("LISTEN", ""),
		TokenFile: env("TOKEN_FILE", "/etc/dtros-node/token"), Certificate: env("CERT", "/etc/dtros-node/fullchain.pem"),
		PrivateKey: env("KEY", "/etc/dtros-node/privkey.pem"), CountryFile: env("COUNTRY_FILE", ""),
		StateDir: env("STATE_DIR", "/var/lib/dtros-node"), Ports: map[uint16]bool{},
		SingBox: env("SINGBOX", ""), ProtocolsFile: env("PROTOCOLS_FILE", ""), Host: env("HOST", ""),
		SiteListen: env("SITE_LISTEN", ""), SiteDir: env("SITE_DIR", ""),
	}
	if err := c.NodeID.Scan(env("ID", "")); err != nil || !c.NodeID.Valid {
		fail("需要有效的 DTROS_NODE_ID", nil)
	}
	c.Capacity, _ = strconv.Atoi(env("MAX_CONNECTIONS", "1024"))
	for _, port := range strings.Split(env("PORTS", "80,443"), ",") {
		n, err := strconv.ParseUint(strings.TrimSpace(port), 10, 16)
		if err != nil || n == 0 {
			fail("DTROS_NODE_PORTS 格式错误", nil)
		}
		c.Ports[uint16(n)] = true
	}
	reload := make(chan struct{}, 1)
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		for range hup {
			select {
			case reload <- struct{}{}:
			default:
			}
		}
	}()
	c.Reload = reload
	if err := nodeagent.Run(ctx, c); err != nil {
		fail("节点启动或运行失败", err)
	}
}
