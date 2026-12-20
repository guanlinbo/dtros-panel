#!/bin/sh
set -eu
umask 077
dest=${1:?指定新备份文件路径}
set -C
docker compose exec -T postgres pg_dump -U dtros -d dtros -Fc > "$dest"
docker compose exec -T postgres pg_restore --list < "$dest" >/dev/null
