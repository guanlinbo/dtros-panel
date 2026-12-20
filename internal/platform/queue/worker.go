package queue

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"dtros.panel/backend/database/generated"
)

type PruneArgs struct{}

func (PruneArgs) Kind() string { return "prune_email_challenges" }

type pruner struct {
	river.WorkerDefaults[PruneArgs]
	queries *generated.Queries
}

func (p *pruner) Work(ctx context.Context, _ *river.Job[PruneArgs]) error {
	if err := p.queries.PruneLimits(ctx); err != nil {
		return err
	}
	if err := p.queries.PruneAuthChallenges(ctx); err != nil {
		return err
	}
	_, err := p.queries.PruneChallenges(ctx)
	return err
}

type SweepArgs struct{}

func (SweepArgs) Kind() string { return "sweep_subscriptions" }

// sweeper 只负责把已到期状态落库。访问判断始终按数据库当前时间计算，不依赖本任务准时执行。
type sweeper struct {
	river.WorkerDefaults[SweepArgs]
	run func(context.Context) error
}

func (s *sweeper) Work(ctx context.Context, _ *river.Job[SweepArgs]) error { return s.run(ctx) }

type DeliverArgs struct{}

func (DeliverArgs) Kind() string { return "deliver_notifications" }

// deliverer 投递通知发件箱。通知行本身保存重试状态，任务失败只影响本轮。
type deliverer struct {
	river.WorkerDefaults[DeliverArgs]
	run func(context.Context) error
}

func (d *deliverer) Work(ctx context.Context, _ *river.Job[DeliverArgs]) error { return d.run(ctx) }

// Tasks 列出 Worker 进程注册的任务。Sweep 为空时不调度订阅维护。
type Tasks struct {
	Mail  *MailWorker
	Sweep func(context.Context) error
	// Deliver 每 10 秒运行一次，为空时不投递通知。
	Deliver func(context.Context) error
}

func minutely(args river.JobArgs) *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Minute), func() (river.JobArgs, *river.InsertOpts) {
		return args, &river.InsertOpts{MaxAttempts: 5, UniqueOpts: river.UniqueOpts{ByPeriod: time.Minute}}
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

func New(pool *pgxpool.Pool, log *slog.Logger, concurrency int, tasks Tasks) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	if tasks.Mail != nil {
		river.AddWorker(workers, tasks.Mail)
	}
	river.AddWorker(workers, &pruner{queries: generated.New(pool)})
	schedule := []*river.PeriodicJob{minutely(PruneArgs{})}
	if tasks.Sweep != nil {
		river.AddWorker(workers, &sweeper{run: tasks.Sweep})
		schedule = append(schedule, minutely(SweepArgs{}))
	}
	if tasks.Deliver != nil {
		river.AddWorker(workers, &deliverer{run: tasks.Deliver})
		schedule = append(schedule, river.NewPeriodicJob(river.PeriodicInterval(10*time.Second), func() (river.JobArgs, *river.InsertOpts) {
			return DeliverArgs{}, &river.InsertOpts{MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByPeriod: 10 * time.Second}}
		}, &river.PeriodicJobOpts{RunOnStart: true}))
	}
	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger: log, Workers: workers, JobTimeout: 15 * time.Second,
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: concurrency}},
		PeriodicJobs: schedule,
	})
}
