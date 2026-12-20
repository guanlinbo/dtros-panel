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
	// 新邀请码的默认返佣基点和佣金冻结小时数。
	CommissionFirstBps  int32 `koanf:"commission_first_bps"`
	CommissionRenewBps  int32 `koanf:"commission_renew_bps"`
	CommissionHoldHours int32 `koanf:"commission_hold_hours"`

	Address     string `koanf:"address"`
	DatabaseURL string `koanf:"database_url"`
	ValkeyAddr  string `koanf:"valkey_addr"`
	PoolSize    int32  `koanf:"pool_size"`
	Workers     int    `koanf:"workers"`
	Tracing     bool   `koanf:"tracing"`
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
	if c.PprofAddress != "" && !loopback(c.PprofAddress) {
		return c, errors.New("pprof address must be a loopback host:port")
	}
	return c, nil
}
