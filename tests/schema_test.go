//go:build integration

package tests

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"dtros.panel/backend/database/generated"
	"dtros.panel/backend/database/migrations"
	"dtros.panel/backend/internal/platform/database"
	"dtros.panel/backend/internal/platform/queue"
	"dtros.panel/backend/internal/routing"
)

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func freshDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	url := os.Getenv("DTROS_TEST_DATABASE_URL")
	if url == "" {
		container, err := postgres.Run(ctx, "postgres:19.0-alpine", postgres.WithDatabase("dtros"), postgres.WithPassword(rand.Text()), postgres.BasicWaitStrategies())
		requireOK(t, err)
		t.Cleanup(func() { requireOK(t, container.Terminate(context.Background())) })
		url, err = container.ConnectionString(ctx, "sslmode=disable")
		requireOK(t, err)
	}
	// 只在随机新建的数据库中执行回滚，绝不重置传入的数据库。
	cfg, err := pgxpool.ParseConfig(url)
	requireOK(t, err)
	admin, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	requireOK(t, err)
	name := "dtros_test_" + strings.ToLower(rand.Text())
	_, err = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	requireOK(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		defer func() { _ = admin.Close(ctx) }()
		_, err := admin.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize())
		requireOK(t, err)
	})
	cfg.ConnConfig.Database = name
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	requireOK(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func TestSchema(t *testing.T) {
	pool := freshDatabase(t)
	ctx := t.Context()
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	p, err := migrations.New(db, pool)
	requireOK(t, err)
	if database.Ready(pool)(ctx) == nil {
		t.Fatal("empty database reported ready")
	}
	for i := 0; i < 2; i++ {
		steps, err := p.Up(ctx)
		requireOK(t, err)
		if len(steps) != 22 {
			t.Fatalf("migrated %d steps", len(steps))
		}
		requireOK(t, database.Ready(pool)(ctx))
		again, err := p.Up(ctx)
		requireOK(t, err)
		if len(again) != 0 {
			t.Fatal("unexpected repeated migration")
		}
		if i == 0 {
			_, err = p.DownTo(ctx, 0)
			requireOK(t, err)
			var count int
			requireOK(t, pool.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename <> 'goose_db_version'").Scan(&count))
			if count != 0 {
				t.Fatalf("%d tables left", count)
			}
		}
	}
	t.Run("worker", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO email_challenges(email,purpose,digest,expires_at) VALUES ('expired','register','x',now()-interval '2 days'),('current','register','y',now()+interval '1 hour')`)
		requireOK(t, err)
		client, err := queue.New(pool, slog.New(slog.NewTextHandler(io.Discard, nil)), 2, queue.Tasks{})
		requireOK(t, err)
		requireOK(t, client.Start(ctx))
		defer func() {
			stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			requireOK(t, client.Stop(stop))
		}()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
			var ok bool
			requireOK(t, pool.QueryRow(ctx, "SELECT count(*)=1 AND min(email)='current' FROM email_challenges").Scan(&ok))
			if ok {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("prune job did not complete")
	})
	exec(t, pool, `INSERT INTO users(email,status) VALUES ('buyer@example.org','active');
 INSERT INTO orders(number,user_id,kind,state,subtotal,amount,currency,snapshot,idempotency_key,request_hash,expires_at)
 SELECT 'one',id,'deposit','pending',500,500,'USD','{}','one','x',now()+interval '1 hour' FROM users;
 INSERT INTO payment_channels(name,provider,secret_ref,fee_bps) VALUES ('local','mock','none',0);
 INSERT INTO nodes(name,region,tags,endpoint,api_version,status) VALUES ('test','JP','{}','test',1,'online');
 INSERT INTO plans(name) VALUES ('standard');
 INSERT INTO plan_versions(plan_id,revision,description,period,period_count,price,currency,quota_bytes,device_limit,rate_bps,renewable,upgradable,reset_rule)
 SELECT id,1,'test','month',1,500,'USD',1000,2,0,true,false,'none' FROM plans;
 INSERT INTO subscriptions(user_id,version_id,state,starts_at) SELECT u.id,v.id,'active',now() FROM users u CROSS JOIN plan_versions v`)
	t.Run("routing", func(t *testing.T) {
		exec(t, pool, `INSERT INTO admins(email,password_hash,totp_secret) VALUES ('admin@example.org','test','test');
 INSERT INTO routing_policies(name,scope) VALUES ('restrictions','global');
 INSERT INTO routing_versions(policy_id,revision,default_action,admin_id) SELECT p.id,1,'allow',a.id FROM routing_policies p CROSS JOIN admins a`)
		reject(t, pool, "23514", "UPDATE routing_policies SET active_revision=1")
		exec(t, pool, `INSERT INTO routing_rules(routing_version_id,priority,action,kind,domain,network,country)
 SELECT id,1,'deny','domain','example.org',NULL::cidr,NULL FROM routing_versions
 UNION ALL SELECT id,2,'deny','suffix','example.net',NULL,NULL FROM routing_versions
 UNION ALL SELECT id,3,'deny','network',NULL,'2001:db8::/32'::cidr,NULL FROM routing_versions
 UNION ALL SELECT id,4,'deny','country',NULL,NULL,'JP' FROM routing_versions`)
		reject(t, pool, "23514", "UPDATE routing_rules SET country='USA'")
		reject(t, pool, "23514", "UPDATE routing_rules SET domain='*.org' WHERE kind='domain'")
		exec(t, pool, "UPDATE routing_versions SET published_at=now(),digest=repeat('x',32)::bytea; UPDATE routing_policies SET active_revision=1")
		reject(t, pool, "23514", "DELETE FROM routing_rules")
		reject(t, pool, "23514", "UPDATE routing_versions SET default_action='deny'")
		var scope generated.ActiveRoutingRulesParams
		requireOK(t, pool.QueryRow(ctx, "SELECT s.id,n.id FROM subscriptions s CROSS JOIN nodes n").Scan(&scope.SubscriptionID, &scope.NodeID))
		snap, err := routing.Load(ctx, generated.New(pool), scope)
		requireOK(t, err)
		if snap.Allows("example.org", netip.MustParseAddr("192.0.2.1"), "US") || snap.Allows("", netip.MustParseAddr("2001:db8::1"), "US") || !snap.Allows("example.edu", netip.MustParseAddr("192.0.2.1"), "US") {
			t.Fatal("wrong published snapshot")
		}
	})
	t.Run("payments_and_traffic", func(t *testing.T) {
		exec(t, pool, "INSERT INTO users(email,status) VALUES ('other@example.org','active')")
		reject(t, pool, "23503", `INSERT INTO orders(number,user_id,kind,state,version_id,subscription_id,subtotal,amount,currency,snapshot,idempotency_key,request_hash,expires_at)
 SELECT 'other',u.id,'renew','pending',s.version_id,s.id,500,500,'USD','{}','renew','x',now()+interval '1 hour' FROM users u CROSS JOIN subscriptions s WHERE u.id<>s.user_id`)
		once(t, pool, `INSERT INTO payments(order_id,channel_id,amount,currency,fee,state) SELECT o.id,c.id,500,'USD',0,'succeeded' FROM orders o CROSS JOIN payment_channels c WHERE c.provider='mock'`)
		once(t, pool, `INSERT INTO payment_events(channel_id,event_key,payload_hash) SELECT id,'event','digest' FROM payment_channels WHERE provider='mock'`)
		once(t, pool, `INSERT INTO traffic_reports(node_id,subscription_id,epoch,sequence,measured_at,upload_total,download_total) SELECT n.id,s.id,n.id,1,now(),3,4 FROM nodes n CROSS JOIN subscriptions s`)
		exec(t, pool, `INSERT INTO traffic_periods(subscription_id,starts_at,quota_bytes) SELECT id,now(),1000 FROM subscriptions;
 INSERT INTO traffic_usage(report_id,subscription_id,period_id,measured_at,upload_bytes,download_bytes,multiplier_bps,charged_bytes)
 SELECT r.id,r.subscription_id,p.id,now(),3,4,10000,7 FROM traffic_reports r CROSS JOIN traffic_periods p`)
		var partition string
		requireOK(t, pool.QueryRow(ctx, "SELECT tableoid::regclass::text FROM traffic_usage").Scan(&partition))
		if partition == "traffic_usage_default" {
			t.Fatal("wrong partition")
		}
		// 兜底分区已有数据：5 个月后的用量先落入默认分区，预建时整体迁入新分区，默认分区清空，结果可重复执行。
		exec(t, pool, `INSERT INTO traffic_usage(report_id,subscription_id,period_id,measured_at,upload_bytes,download_bytes,multiplier_bps,charged_bytes)
 SELECT r.id,r.subscription_id,p.id,date_trunc('month', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'+interval '5 months 1 day',1,1,10000,2
 FROM traffic_reports r CROSS JOIN traffic_periods p`)
		var stranded, created int
		requireOK(t, pool.QueryRow(ctx, "SELECT count(*) FROM traffic_usage_default").Scan(&stranded))
		if stranded != 1 {
			t.Fatalf("future usage not in default partition: %d", stranded)
		}
		requireOK(t, pool.QueryRow(ctx, "SELECT ensure_traffic_partitions(6)").Scan(&created))
		var moved string
		requireOK(t, pool.QueryRow(ctx, "SELECT tableoid::regclass::text FROM traffic_usage WHERE charged_bytes=2").Scan(&moved))
		requireOK(t, pool.QueryRow(ctx, "SELECT count(*) FROM traffic_usage_default").Scan(&stranded))
		now := time.Now().UTC()
		want := "traffic_usage_" + time.Date(now.Year(), now.Month()+5, 1, 0, 0, 0, 0, time.UTC).Format("200601")
		if created < 1 || stranded != 0 || moved != want {
			t.Fatalf("partition backfill created=%d stranded=%d moved=%s want %s", created, stranded, moved, want)
		}
		requireOK(t, pool.QueryRow(ctx, "SELECT ensure_traffic_partitions(6)").Scan(&created))
		if created != 0 {
			t.Fatalf("second run created %d partitions", created)
		}
		reject(t, pool, "23514", "UPDATE plan_versions SET price=1")
	})
	t.Run("ledger", func(t *testing.T) {
		exec(t, pool, "INSERT INTO ledger_accounts(kind,currency) VALUES ('clearing','USD'),('revenue','USD'),('expense','USD')")
		reject(t, pool, "23514", "INSERT INTO ledger_transactions(business_key,currency,reason) VALUES ('empty','USD','test')")
		const post = `INSERT INTO ledger_transactions(business_key,currency,reason) VALUES ('posting','USD','test');
 INSERT INTO ledger_entries(transaction_id,account_id,currency,amount)
 SELECT t.id,a.id,'USD',CASE WHEN kind='clearing' THEN 500 ELSE -500 END FROM ledger_transactions t CROSS JOIN ledger_accounts a`
		reject(t, pool, "23514", post)
		reject(t, pool, "23514", post+` WHERE kind <> 'expense';
 SET CONSTRAINTS ALL IMMEDIATE;
 INSERT INTO ledger_entries(transaction_id,account_id,currency,amount)
 SELECT t.id,a.id,'USD',42 FROM ledger_transactions t CROSS JOIN ledger_accounts a WHERE kind='expense'`)
		exec(t, pool, post+" WHERE kind <> 'expense'")
		reject(t, pool, "23514", `INSERT INTO ledger_entries(transaction_id,account_id,currency,amount) SELECT t.id,a.id,'USD',42 FROM ledger_transactions t CROSS JOIN ledger_accounts a WHERE kind='expense'`)
		for _, sql := range []string{"UPDATE ledger_entries SET amount=1", "DELETE FROM ledger_entries", "TRUNCATE ledger_entries"} {
			reject(t, pool, "23514", sql)
		}
	})
}

func exec(t *testing.T, p *pgxpool.Pool, query string) {
	t.Helper()
	_, err := p.Exec(t.Context(), query)
	requireOK(t, err)
}

func reject(t *testing.T, p *pgxpool.Pool, code, query string) {
	t.Helper()
	_, err := p.Exec(t.Context(), query)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != code {
		t.Fatalf("want SQLSTATE %s, got %v", code, err)
	}
}

func once(t *testing.T, p *pgxpool.Pool, query string) {
	t.Helper()
	ctx := t.Context()
	results := make(chan error, 8)
	for range cap(results) {
		go func() { _, err := p.Exec(ctx, query); results <- err }()
	}
	success := 0
	for range cap(results) {
		err := <-results
		if err == nil {
			success++
			continue
		}
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "23505" {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("accepted %d concurrent writes", success)
	}
}
