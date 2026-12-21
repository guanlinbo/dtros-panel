package config

import "testing"

func TestLoad(t *testing.T) {
	t.Setenv("DTROS_CONFIG", "../../../configs/development.yaml")
	t.Setenv("DTROS_DATABASE_URL", "postgres://localhost/test")
	t.Setenv("DTROS_ADDRESS", "localhost:9000")
	t.Setenv("DTROS_POOL_SIZE", "4")
	t.Setenv("DTROS_WORKERS", "2")
	t.Setenv("DTROS_TRACING", "true")
	c, err := Load()
	if err != nil || c.Address != "localhost:9000" || c.PoolSize != 4 || !c.Tracing {
		t.Fatal("override failed", err)
	}
	for _, key := range []string{"DTROS_DATABASE_URL", "DTROS_POOL_SIZE", "DTROS_ADDRESS", "DTROS_CONFIG"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "")
			if key == "DTROS_CONFIG" {
				t.Setenv(key, "missing")
			}
			if _, err := Load(); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
}

func TestInvalidWorkerCount(t *testing.T) {
	t.Setenv("DTROS_CONFIG", "../../../configs/development.yaml")
	t.Setenv("DTROS_DATABASE_URL", "postgres://localhost/test")
	t.Setenv("DTROS_WORKERS", "invalid")
	if _, err := Load(); err == nil {
		t.Fatal("invalid worker count accepted")
	}
}

func TestCommissionBounds(t *testing.T) {
	t.Setenv("DTROS_CONFIG", "../../../configs/development.yaml")
	t.Setenv("DTROS_DATABASE_URL", "postgres://localhost/test")
	c, err := Load()
	if err != nil || c.CommissionFirstBps != 1000 || c.CommissionHoldHours != 168 {
		t.Fatal("commission defaults", c.CommissionFirstBps, err)
	}
	for key, value := range map[string]string{"DTROS_COMMISSION_FIRST_BPS": "10001", "DTROS_COMMISSION_RENEW_BPS": "-1", "DTROS_COMMISSION_HOLD_HOURS": "8761"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := Load(); err == nil {
				t.Fatal("out of range commission accepted")
			}
		})
	}
}

func TestNodeBounds(t *testing.T) {
	t.Setenv("DTROS_CONFIG", "../../../configs/development.yaml")
	t.Setenv("DTROS_DATABASE_URL", "postgres://localhost/test")
	c, err := Load()
	if err != nil || c.NodeTokenDays != 365 || c.NodeOfflineSeconds != 120 {
		t.Fatal("node defaults", c.NodeTokenDays, c.NodeOfflineSeconds, err)
	}
	if c.PayWindowMinutes != 30 || c.MaxDeposit != 1_000_000_000 {
		t.Fatal("billing defaults", c.PayWindowMinutes, c.MaxDeposit)
	}
	for key, value := range map[string]string{"DTROS_NODE_TOKEN_DAYS": "3651", "DTROS_NODE_OFFLINE_SECONDS": "44", "DTROS_PAY_WINDOW_MINUTES": "4", "DTROS_MAX_DEPOSIT": "1000000000001"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := Load(); err == nil {
				t.Fatal("out of range node option accepted")
			}
		})
	}
}

func TestPprofAddress(t *testing.T) {
	t.Setenv("DTROS_CONFIG", "../../../configs/development.yaml")
	t.Setenv("DTROS_DATABASE_URL", "postgres://localhost/test")
	if c, err := Load(); err != nil || c.PprofAddress != "" {
		t.Fatal("pprof must default to off", c.PprofAddress, err)
	}
	for _, ok := range []string{"127.0.0.1:6060", "[::1]:6060", "localhost:6060", "127.0.0.2:6060"} {
		t.Setenv("DTROS_PPROF_ADDRESS", ok)
		if c, err := Load(); err != nil || c.PprofAddress != ok {
			t.Fatalf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{":6060", "0.0.0.0:6060", "[::]:6060", "10.0.0.1:6060", "example.com:6060", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:70000", "127.0.0.1:x"} {
		t.Setenv("DTROS_PPROF_ADDRESS", bad)
		if _, err := Load(); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
}
