#!/bin/sh
set -eu
src=${1:?指定可信的自定义格式备份}
db=${2:?指定全新数据库名}
case "$db" in ''|[0-9]*|*[!a-z0-9_]*) echo "invalid database name" >&2; exit 2;; esac
[ "${#db}" -le 63 ]
docker compose exec -T postgres pg_restore --list < "$src" >/dev/null
docker compose exec -T postgres createdb -U dtros -T template0 "$db"
docker compose exec -T postgres pg_restore -U dtros --no-owner --exit-on-error --single-transaction -d "$db" < "$src"
