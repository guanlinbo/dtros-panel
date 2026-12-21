package config

import (
	"errors"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

type Config struct {
	AuthKeys       string `koanf:"auth_keys"`
	Review         bool   `koanf:"review"`
	RequireInvite  bool   `koanf:"require_invite"`
	SMTPHost       string `koanf:"smtp_host"`
	SMTPFrom       string `koanf:"smtp_from"`
	SMTPUser       string `koanf:"smtp_user"`
	SMTPPassword   string `koanf:"smtp_password"`
	SMTPPort       int    `koanf:"smtp_port"`
	SMTPPlain      bool   `koanf:"smtp_plain"`
	GoogleClientID string `koanf:"google_client_id"`
	GoogleSecret   string `koanf:"google_secret"`
	GoogleRedirect string `koanf:"google_redirect"`
	RPID           string `koanf:"rp_id"`
	Origin         string `koanf:"origin"`
	TrustProxy     bool   `koanf:"trust_proxy"`
	PaymentSecrets string `koanf:"payment_secrets"`
	// 附件存储目录，为空时上传与下载返回 503。
	AttachmentDir string `koanf:"attachment_dir"`
	// 节点程序目录，含 node-linux-amd64 与 node-linux-arm64，供一键安装脚本下载。
	NodeDist string `koanf:"node_dist"`
	// 新邀请码的默认返佣基点和佣金冻结小时数。
	CommissionFirstBps  int32 `koanf:"commission_first_bps"`
	CommissionRenewBps  int32 `koanf:"commission_renew_bps"`
	CommissionHoldHours int32 `koanf:"commission_hold_hours"`
	// 节点令牌有效天数（1..3650）与心跳超时秒数（45..3600），0 取默认 365 天与 120 秒。
	NodeTokenDays      int32 `koanf:"node_token_days"`
	NodeOfflineSeconds int32 `koanf:"node_offline_seconds"`
	// 外部支付截止分钟数（5..1440）与单笔充值上限（1..1000000000000，币种最小单位），0 取默认 30 与 1000000000。
	PayWindowMinutes int32 `koanf:"pay_window_minutes"`
	MaxDeposit       int64 `koanf:"max_deposit"`

	Address     string `koanf:"address"`
	DatabaseURL string `koanf:"database_url"`
	// 为真时连接串必须是 sslmode=verify-full（校验证书与主机名），否则拒绝启动，见决策 0018。
	DatabaseRequireTLS bool   `koanf:"database_require_tls"`
	ValkeyAddr         string `koanf:"valkey_addr"`
	PoolSize           int32  `koanf:"pool_size"`
	Workers            int    `koanf:"workers"`
	Tracing            bool   `koanf:"tracing"`
	// 诊断监听地址，为空关闭。只允许回环地址，见决策 0010。
	PprofAddress string `koanf:"pprof_address"`
}

// loopback 判断地址是否只监听本机回环接口。
func loopback(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port == "" {
		return false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func Load() (Config, error) {
	var c Config
	path := os.Getenv("DTROS_CONFIG")
	if path == "" {
		path = "configs/development.yaml"
	}
	k := koanf.New(".")
	if err := k.Load(file.Provider(path), yaml.Parser()); err != nil {
		return c, errors.New("cannot read configuration")
	}
	if err := k.Load(env.Provider("DTROS_", "", func(key string) string { return strings.ToLower(strings.TrimPrefix(key, "DTROS_")) }), nil); err != nil {
		return c, err
	}
	if err := k.Unmarshal("", &c); err != nil {
		return c, errors.New("invalid configuration values")
	}
	if _, _, err := net.SplitHostPort(c.Address); err != nil {
		return c, errors.New("invalid address")
	}
	if c.DatabaseURL == "" || c.PoolSize < 2 || c.PoolSize > 100 || c.Workers < 1 || c.Workers > 100 {
		return c, errors.New("database URL required, pool size 2..100, workers 1..100")
	}
	if c.CommissionFirstBps < 0 || c.CommissionFirstBps > 10000 || c.CommissionRenewBps < 0 || c.CommissionRenewBps > 10000 || c.CommissionHoldHours < 0 || c.CommissionHoldHours > 8760 {
		return c, errors.New("commission rates 0..10000 bps, hold 0..8760 hours")
	}
	if (c.NodeTokenDays != 0 && (c.NodeTokenDays < 1 || c.NodeTokenDays > 3650)) || (c.NodeOfflineSeconds != 0 && (c.NodeOfflineSeconds < 45 || c.NodeOfflineSeconds > 3600)) {
		return c, errors.New("node token 1..3650 days, offline timeout 45..3600 seconds")
	}
	if (c.PayWindowMinutes != 0 && (c.PayWindowMinutes < 5 || c.PayWindowMinutes > 1440)) || c.MaxDeposit < 0 || c.MaxDeposit > 1_000_000_000_000 {
		return c, errors.New("pay window 5..1440 minutes, max deposit 1..1000000000000")
	}
	if c.PprofAddress != "" && !loopback(c.PprofAddress) {
		return c, errors.New("pprof address must be a loopback host:port")
	}
	return c, nil
}
