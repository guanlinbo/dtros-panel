#!/bin/sh
# 在空白开发环境中初始化配置。已部署时保留现有密钥和端口设置。
set -eu
cd "$(dirname "$0")/.."
docker compose version >/dev/null
command -v make >/dev/null || { echo '请先安装 make' >&2; exit 1; }
if [ ! -e .env ]; then
    if docker volume inspect dtros-panel_postgres >/dev/null 2>&1; then
        echo '检测到已有数据库卷，请先恢复原有 .env，避免更换密钥。' >&2
        exit 1
    fi
    (
        umask 077
        set -C
        db_password=$(openssl rand -hex 24)
        auth_keys=$(openssl rand -hex 32)
        printf 'POSTGRES_PASSWORD=%s\nDTROS_AUTH_KEYS=%s\nDTROS_DB_MIGRATE_PASSWORD=%s\nDTROS_DB_API_PASSWORD=%s\nDTROS_DB_WORKER_PASSWORD=%s\nPANEL_PORT=8080\n' \
            "$db_password" "$auth_keys" "$(openssl rand -hex 24)" "$(openssl rand -hex 24)" "$(openssl rand -hex 24)" > .env
    )
fi
make up
docker compose ps -a
