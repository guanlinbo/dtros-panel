package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dtros.panel/backend/internal/platform/keys"
	"dtros.panel/backend/internal/platform/mail"

	"dtros.panel/backend/internal/billing"
	"dtros.panel/backend/internal/nodes"
	"dtros.panel/backend/internal/notify"
	"dtros.panel/backend/internal/platform/config"
	"dtros.panel/backend/internal/platform/database"
	"dtros.panel/backend/internal/platform/diagnostics"
	"dtros.panel/backend/internal/platform/queue"
	"dtros.panel/backend/internal/promotion"
	"dtros.panel/backend/internal/subscription"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, c)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err = database.Ready(pool)(ctx); err != nil {
		return err
	}
	ring, err := keys.Parse(c.AuthKeys)
	if err != nil {
		return err
	}
	sender, err := mail.New(c)
	if err != nil {
		return err
	}
	subs, payments, fleet := subscription.New(pool), billing.New(pool, nil, billing.Options{}), nodes.New(pool, nil, ring, nodes.Options{TokenDays: c.NodeTokenDays, OfflineSeconds: c.NodeOfflineSeconds})
	rewards := promotion.New(pool, nil, ring, promotion.Options{})
	sweep := func(ctx context.Context) error {
		// 自动续费先于过期处理，到期窗口内的订阅有机会在过期前续上。
		_, renewErr := payments.Renew(ctx)
		return errors.Join(renewErr, subs.Sweep(ctx), payments.Sweep(ctx), fleet.Sweep(ctx), rewards.Sweep(ctx))
	}
	// 单轮投递受 15 秒任务超时约束，Deliver 在剩余时间不足一封邮件时停止认领。
	notices := notify.New(pool, nil, sender)
	deliver := func(ctx context.Context) error {
		_, err := notices.Deliver(ctx, 20)
		return err
	}
	client, err := queue.New(pool, log, c.Workers, queue.Tasks{Mail: &queue.MailWorker{Ring: ring, Sender: sender}, Sweep: sweep, Deliver: deliver})
	if err != nil {
		return err
	}
	stopDiagnostics, err := diagnostics.Start(log, c.PprofAddress)
	if err != nil {
		return err
	}
	defer func() { _ = stopDiagnostics(context.Background()) }()
	// 信号只停止取新任务，给在途任务留出完成时间。
	if err = client.Start(context.WithoutCancel(ctx)); err != nil {
		return err
	}
	<-ctx.Done()
	drain, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return client.Stop(drain)
}
