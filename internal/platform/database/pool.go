package database

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"dtros.panel/backend/internal/platform/config"
)

// VerifiesServer 判断主连接与全部回退连接都使用 TLS 并校验证书链与主机名（sslmode=verify-full）。
// require 与 verify-ca 跳过主机名校验，prefer 与 allow 含明文回退，都返回 false。
func VerifiesServer(c pgconn.Config) bool {
	if c.TLSConfig == nil || c.TLSConfig.InsecureSkipVerify {
		return false
	}
	for _, f := range c.Fallbacks {
		if f.TLSConfig == nil || f.TLSConfig.InsecureSkipVerify {
			return false
		}
	}
	return true
}

func Open(ctx context.Context, c config.Config) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(c.DatabaseURL)
	if err != nil {
		return nil, errors.New("invalid database connection configuration")
	}
	if c.DatabaseRequireTLS && !VerifiesServer(cfg.ConnConfig.Config) {
		return nil, errors.New("database connection must use sslmode=verify-full")
	}
	cfg.MaxConns = c.PoolSize
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	cfg.ConnConfig.ConnectTimeout = 4 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("cannot create pool")
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = pool.Ping(probe); err != nil {
		pool.Close()
		return nil, errors.New("database unavailable")
	}
	return pool, nil
}
