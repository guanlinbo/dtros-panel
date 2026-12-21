//go:build integration

package tests

import (
	"crypto/rand"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"dtros.panel/backend/database/migrations"
	"dtros.panel/backend/internal/platform/database"
)

// rolePool 以指定登录角色连接 base 所在的库。
func rolePool(t *testing.T, base *pgxpool.Pool, role, password string) *pgxpool.Pool {
	t.Helper()
	cfg := base.Config().Copy()
	cfg.ConnConfig.User, cfg.ConnConfig.Password = role, password
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	requireOK(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func applyRoles(t *testing.T, super *pgxpool.Pool) {
	t.Helper()
	sql, err := os.ReadFile("../database/roles.sql")
	requireOK(t, err)
	_, err = super.Exec(t.Context(), string(sql))
	requireOK(t, err)
}

// runtimeDatabase 建立新库，按 database/roles.sql 拆分角色，以迁移角色执行迁移，返回 dtros_api 连接池。
// 使用外部 DTROS_TEST_DATABASE_URL 时角色是集群级对象，不在外部集群上创建，退回超级用户连接。
func runtimeDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	super := freshDatabase(t)
	if os.Getenv("DTROS_TEST_DATABASE_URL") != "" {
		migrate(t, super)
		return super
	}
	pools := splitRoles(t, super)
	return pools["dtros_api"]
}

func migrate(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	p, err := migrations.New(db, pool)
	requireOK(t, err)
	_, err = p.Up(t.Context())
	requireOK(t, err)
}

// splitRoles 执行角色脚本、迁移并再次执行脚本，返回各登录角色的连接池。
func splitRoles(t *testing.T, super *pgxpool.Pool) map[string]*pgxpool.Pool {
	t.Helper()
	applyRoles(t, super)
	pools := map[string]*pgxpool.Pool{}
	for _, role := range []string{"dtros_migrate", "dtros_api", "dtros_worker"} {
		password := rand.Text()
		_, err := super.Exec(t.Context(), "ALTER ROLE "+pgx.Identifier{role}.Sanitize()+" PASSWORD "+quote(password))
		requireOK(t, err)
		pools[role] = rolePool(t, super, role, password)
	}
	migrate(t, pools["dtros_migrate"])
	applyRoles(t, super)
	return pools
}

// quote 生成 SQL 字符串字面量；口令来自 rand.Text，只含 Base32 字符。
func quote(s string) string { return "'" + s + "'" }

func sqlState(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

// TestRuntimeRoles 验证运行角色不能执行 DDL、截断、禁用触发器或绕过触发器，迁移对象归属主，分区预建仍可用。
func TestRuntimeRoles(t *testing.T) {
	if os.Getenv("DTROS_TEST_DATABASE_URL") != "" {
		t.Skip("roles are cluster-wide; not created on an external test cluster")
	}
	super := freshDatabase(t)
	pools := splitRoles(t, super)
	ctx := t.Context()
	// 重复执行脚本不报错，也不改变结果。
	applyRoles(t, super)

	var foreign int
	requireOK(t, super.QueryRow(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relkind IN ('r','p','S','v','m') AND c.relowner<>'dtros_owner'::regrole`).Scan(&foreign))
	var foreignFuncs int
	requireOK(t, super.QueryRow(ctx, `SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
 WHERE n.nspname='public' AND p.proowner<>'dtros_owner'::regrole`).Scan(&foreignFuncs))
	if foreign != 0 || foreignFuncs != 0 {
		t.Fatalf("%d relations and %d functions not owned by dtros_owner", foreign, foreignFuncs)
	}

	for _, role := range []string{"dtros_api", "dtros_worker"} {
		pool := pools[role]
		t.Run(role, func(t *testing.T) {
			requireOK(t, database.Ready(pool)(ctx))
			_, err := pool.Exec(ctx, "INSERT INTO users(email,status) VALUES ($1,'active')", role+"@example.org")
			requireOK(t, err)
			denied := map[string]string{
				"create table":     "CREATE TABLE intruder(id int)",
				"create temp":      "CREATE TEMP TABLE intruder(id int)",
				"alter table":      "ALTER TABLE users ADD COLUMN intruder int",
				"drop table":       "DROP TABLE auth_limits",
				"truncate":         "TRUNCATE auth_limits",
				"disable trigger":  "ALTER TABLE ledger_entries DISABLE TRIGGER ALL",
				"replication role": "SET session_replication_role = replica",
				"create function":  "CREATE FUNCTION intruder() RETURNS int LANGUAGE sql AS 'SELECT 1'",
				"goose version":    "DELETE FROM goose_db_version",
				"create role":      "CREATE ROLE intruder",
			}
			for name, stmt := range denied {
				_, err := pool.Exec(ctx, stmt)
				if code := sqlState(err); code != "42501" && code != "42P01" {
					t.Errorf("%s: want permission denied, got %v", name, err)
				}
			}
			// 非属主的 GRANT 只产生警告，不会真正授予。
			_, err = pool.Exec(ctx, "GRANT ALL ON users TO PUBLIC")
			requireOK(t, err)
			var leaked bool
			requireOK(t, super.QueryRow(ctx, "SELECT has_table_privilege('public','users','SELECT')").Scan(&leaked))
			if leaked {
				t.Error("runtime role granted table access to PUBLIC")
			}
			// 分区预建经 SECURITY DEFINER 函数执行，新分区归属主，运行角色可写。
			var created int
			requireOK(t, pool.QueryRow(ctx, "SELECT ensure_traffic_partitions(8)").Scan(&created))
		})
	}
	var partOwners int
	requireOK(t, super.QueryRow(ctx, `SELECT count(*) FROM pg_inherits i JOIN pg_class c ON c.oid=i.inhrelid
 WHERE i.inhparent='traffic_usage'::regclass AND c.relowner<>'dtros_owner'::regrole`).Scan(&partOwners))
	if partOwners != 0 {
		t.Fatalf("%d traffic partitions not owned by dtros_owner", partOwners)
	}
	// 迁移角色登录即为属主，但同样不是超级用户。
	var current string
	var superuser bool
	requireOK(t, pools["dtros_migrate"].QueryRow(ctx, "SELECT current_user, (SELECT rolsuper FROM pg_roles WHERE rolname=session_user)").Scan(&current, &superuser))
	if current != "dtros_owner" || superuser {
		t.Fatalf("migrate session runs as %s superuser=%v", current, superuser)
	}
}

// TestRolesUpgrade 模拟旧部署：超级用户建好全部对象后执行角色脚本，属主整体转给 dtros_owner，
// 迁移角色可回滚并重做最近一步，运行角色可读写。
func TestRolesUpgrade(t *testing.T) {
	if os.Getenv("DTROS_TEST_DATABASE_URL") != "" {
		t.Skip("roles are cluster-wide; not created on an external test cluster")
	}
	super := freshDatabase(t)
	ctx := t.Context()
	migrate(t, super)
	applyRoles(t, super)
	var foreign int
	requireOK(t, super.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relkind IN ('r','p','S','v','m') AND c.relowner<>'dtros_owner'::regrole)
 + (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.proowner<>'dtros_owner'::regrole)`).Scan(&foreign))
	if foreign != 0 {
		t.Fatalf("%d objects still owned by the old superuser", foreign)
	}
	password := rand.Text()
	_, err := super.Exec(ctx, "ALTER ROLE dtros_migrate PASSWORD "+quote(password))
	requireOK(t, err)
	owner := rolePool(t, super, "dtros_migrate", password)
	db := stdlib.OpenDBFromPool(owner)
	defer func() { _ = db.Close() }()
	p, err := migrations.New(db, owner)
	requireOK(t, err)
	_, err = p.Down(ctx)
	requireOK(t, err)
	steps, err := p.Up(ctx)
	requireOK(t, err)
	if len(steps) != 1 {
		t.Fatalf("redo applied %d steps", len(steps))
	}
	applyRoles(t, super)
	_, err = super.Exec(ctx, "ALTER ROLE dtros_api PASSWORD "+quote(password))
	requireOK(t, err)
	api := rolePool(t, super, "dtros_api", password)
	requireOK(t, database.Ready(api)(ctx))
	_, err = api.Exec(ctx, "INSERT INTO users(email,status) VALUES ('upgrade@example.org','active')")
	requireOK(t, err)
	// 重做的迁移新建的表同样对运行角色开放。
	var readable bool
	requireOK(t, super.QueryRow(ctx, "SELECT has_table_privilege('dtros_api','node_endpoints','INSERT')").Scan(&readable))
	if !readable {
		t.Fatal("table recreated by migration not granted to runtime role")
	}
}
