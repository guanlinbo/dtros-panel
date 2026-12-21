#!/bin/sh
# 以超级用户执行 database/roles.sql 并设置登录角色口令。可重复执行：首次部署在迁移前运行，每次迁移后再运行一次。
# 连接参数取 PGHOST、PGUSER、PGDATABASE、PGPASSWORD 等标准变量；口令取下列环境变量，不经命令行参数传递。
set -eu
sql=${DTROS_ROLES_SQL:-/roles.sql}
check() {
  if [ "${#2}" -lt 16 ]; then
    echo "$1 must be at least 16 characters" >&2
    exit 2
  fi
}
check DTROS_DB_MIGRATE_PASSWORD "${DTROS_DB_MIGRATE_PASSWORD:-}"
check DTROS_DB_API_PASSWORD "${DTROS_DB_API_PASSWORD:-}"
check DTROS_DB_WORKER_PASSWORD "${DTROS_DB_WORKER_PASSWORD:-}"
# 各登录角色的连接数上限（决策 0018），按部署的连接池大小设置，1..500。
limit() {
  case "$2" in ''|*[!0-9]*) echo "$1 must be an integer 1..500" >&2; exit 2;; esac
  if [ "$2" -lt 1 ] || [ "$2" -gt 500 ]; then
    echo "$1 must be an integer 1..500" >&2
    exit 2
  fi
}
DTROS_DB_MIGRATE_CONN_LIMIT=${DTROS_DB_MIGRATE_CONN_LIMIT:-5}
DTROS_DB_API_CONN_LIMIT=${DTROS_DB_API_CONN_LIMIT:-20}
DTROS_DB_WORKER_CONN_LIMIT=${DTROS_DB_WORKER_CONN_LIMIT:-20}
limit DTROS_DB_MIGRATE_CONN_LIMIT "$DTROS_DB_MIGRATE_CONN_LIMIT"
limit DTROS_DB_API_CONN_LIMIT "$DTROS_DB_API_CONN_LIMIT"
limit DTROS_DB_WORKER_CONN_LIMIT "$DTROS_DB_WORKER_CONN_LIMIT"
export DTROS_DB_MIGRATE_CONN_LIMIT DTROS_DB_API_CONN_LIMIT DTROS_DB_WORKER_CONN_LIMIT
psql -X -q -v ON_ERROR_STOP=1 -f "$sql"
# 关闭本会话的语句日志，避免 ALTER ROLE ... PASSWORD 进入服务器日志。
psql -X -q -v ON_ERROR_STOP=1 <<'SQL'
SET log_statement = 'none';
SET log_min_duration_statement = -1;
SET log_min_error_statement = 'panic';
\getenv migrate_password DTROS_DB_MIGRATE_PASSWORD
\getenv api_password DTROS_DB_API_PASSWORD
\getenv worker_password DTROS_DB_WORKER_PASSWORD
ALTER ROLE dtros_migrate PASSWORD :'migrate_password';
ALTER ROLE dtros_api PASSWORD :'api_password';
ALTER ROLE dtros_worker PASSWORD :'worker_password';
\getenv migrate_limit DTROS_DB_MIGRATE_CONN_LIMIT
\getenv api_limit DTROS_DB_API_CONN_LIMIT
\getenv worker_limit DTROS_DB_WORKER_CONN_LIMIT
ALTER ROLE dtros_migrate CONNECTION LIMIT :migrate_limit;
ALTER ROLE dtros_api CONNECTION LIMIT :api_limit;
ALTER ROLE dtros_worker CONNECTION LIMIT :worker_limit;
-- 重新加载配置，dbcerts 续签的服务端证书对新连接生效，已有连接不受影响。
SELECT pg_reload_conf() \g /dev/null
SQL
echo "database roles applied"
