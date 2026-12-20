package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	"dtros.panel/backend/database/migrations"
	"dtros.panel/backend/internal/platform/config"
	"dtros.panel/backend/internal/platform/database"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return errors.New("usage: migrate up|down|status")
	}
	root, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(root, 3*time.Minute)
	defer cancel()
	c, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, c)
	if err != nil {
		return err
	}
	defer pool.Close()
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	p, err := migrations.New(db, pool)
	if err != nil {
		return err
	}
	switch os.Args[1] {
	case "up":
		_, err = p.Up(ctx)
	case "down":
		_, err = p.Down(ctx)
	case "status":
	default:
		return errors.New("unknown command")
	}
	if err != nil {
		return err
	}
	version, err := p.GetDBVersion(ctx)
	if err == nil {
		fmt.Printf("schema version %d\n", version)
	}
	return err
}
