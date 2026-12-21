#!/bin/sh
# 数据库口令与服务端证书轮换，见决策 0018。在仓库根目录执行，需要能读写 .env。
#   sh scripts/db-rotate.sh password migrate|api|worker|postgres
#   sh scripts/db-rotate.sh cert
# 默认改写 ./.env；DTROS_ENV_FILE 指定其他文件，Compose 项目名取 COMPOSE_PROJECT_NAME。
# 新口令只写入 .env 并经环境变量交给 psql，不出现在命令行参数与数据库日志中。
set -eu
ENV_FILE=${DTROS_ENV_FILE:-.env}
usage() {
  echo "usage: db-rotate.sh password migrate|api|worker|postgres | cert" >&2
  exit 2
}
[ -f "$ENV_FILE" ] || { echo "$ENV_FILE not found" >&2; exit 2; }
[ -f compose.yaml ] || { echo "run from the repository root" >&2; exit 2; }
compose() { docker compose --env-file "$ENV_FILE" "$@"; }

# set_env 原子改写一项，值加单引号由 Compose 按字面读取；口令为十六进制，不含引号与换行。
set_env() {
  dir=$(dirname "$ENV_FILE")
  tmp=$(umask 077 && mktemp "$dir/.env.XXXXXX")
  grep -v "^$1=" "$ENV_FILE" > "$tmp" || true
  printf "%s='%s'\n" "$1" "$2" >> "$tmp"
  chmod 600 "$tmp"
  mv "$tmp" "$ENV_FILE"
}

case "${1:-}" in
password)
  case "${2:-}" in
    migrate) var=DTROS_DB_MIGRATE_PASSWORD service= ;;
    api) var=DTROS_DB_API_PASSWORD service=api ;;
    worker) var=DTROS_DB_WORKER_PASSWORD service=worker ;;
    postgres) var=POSTGRES_PASSWORD service= ;;
    *) usage ;;
  esac
  DTROS_NEW_PASSWORD=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
  [ "${#DTROS_NEW_PASSWORD}" -eq 48 ] || { echo "cannot generate password" >&2; exit 1; }
  export DTROS_NEW_PASSWORD
  if [ "$2" = postgres ]; then
    # 引导超级用户经容器内本地套接字修改；先改库再写 .env，中途失败时本地套接字仍可登录修复。
    compose exec -T -e DTROS_NEW_PASSWORD postgres psql -X -q -v ON_ERROR_STOP=1 -U dtros -d dtros <<'SQL'
SET log_statement = 'none';
SET log_min_duration_statement = -1;
SET log_min_error_statement = 'panic';
\getenv new_password DTROS_NEW_PASSWORD
ALTER ROLE dtros PASSWORD :'new_password';
SQL
    set_env "$var" "$DTROS_NEW_PASSWORD"
    # POSTGRES_PASSWORD 属于 postgres 服务的环境变量，下次 compose up 会重建该容器（数据卷不变）。
    echo "note: the next 'docker compose up' recreates the postgres container; run it in a maintenance window" >&2
  else
    # 先写 .env 再由 roles 服务写入数据库；roles 失败时重新执行 compose up 即可补齐。
    set_env "$var" "$DTROS_NEW_PASSWORD"
    compose run --rm roles >/dev/null
    # 已有连接不受影响；连接池新建连接在重建前认证失败，单实例下有数秒不可用。
    if [ -n "$service" ]; then
      compose up -d --no-deps --force-recreate --wait "$service"
    fi
  fi
  unset DTROS_NEW_PASSWORD
  echo "rotated $var"
  ;;
cert)
  compose run --rm dbcerts /app/dbcert -ca /ca -tls /tls -trust /trust -owner 70:70 -rotate
  # 新证书对新连接生效，CA 不变，客户端无需重启。
  compose exec -T postgres psql -X -q -v ON_ERROR_STOP=1 -U dtros -d dtros -c 'SELECT pg_reload_conf()' >/dev/null
  echo "server certificate rotated"
  ;;
*) usage ;;
esac
