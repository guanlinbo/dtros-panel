#!/usr/bin/env bash
# 从加密备份恢复数据库与附件到新库和新卷，并核对两者一致，见决策 0019。
#   bash scripts/restore-encrypted.sh 备份目录 新库名 私钥文件
# 私钥文件只读挂进无网络的一次性容器，不进入命令行参数与环境变量。不切换线上数据，不删除已有库或卷。
# DTROS_ENV_FILE 指定 env 文件（默认 .env），COMPOSE_PROJECT_NAME 指定项目。
set -euo pipefail
dir=${1:?指定备份目录}
db=${2:?指定全新数据库名}
identity=${3:?指定私钥文件}
ENV_FILE=${DTROS_ENV_FILE:-.env}
fail() { echo "restore: $*" >&2; exit 2; }
[ -f compose.yaml ] || fail "run from the repository root"
[ -f "$ENV_FILE" ] || fail "$ENV_FILE not found"
case "$db" in ''|[0-9]*|*[!a-z0-9_]*) fail "invalid database name" ;; esac
[ "${#db}" -le 40 ] || fail "database name too long"
[ -r "$identity" ] || fail "identity file not readable"
identity=$(realpath "$identity")
compose() { docker compose --env-file "$ENV_FILE" "$@"; }

# 密文完整性：大小与 SHA-256 必须与 manifest 一致。
[ -f "$dir/manifest" ] || fail "manifest missing"
checked=0
while read -r kind name size sum; do
  [ "$kind" = file ] || continue
  case "$name" in db.dump.age|attachments.tar.age) ;; *) fail "unexpected file $name" ;; esac
  [ "$(stat -c %s "$dir/$name")" = "$size" ] || fail "$name size mismatch"
  [ "$(sha256sum "$dir/$name" | cut -d ' ' -f 1)" = "$sum" ] || fail "$name checksum mismatch"
  checked=$((checked + 1))
done < "$dir/manifest"
[ "$checked" = 2 ] || fail "manifest must list db.dump.age and attachments.tar.age"

api=$(compose ps -q api)
[ -n "$api" ] || fail "api container is not running"
image=$(docker inspect -f '{{.Image}}' "$api")
project=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' "$api")
volume="${project}_attachments_${db}"
if docker volume inspect "$volume" > /dev/null 2>&1; then fail "volume $volume already exists"; fi

unseal() {
  docker run --rm -i --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
    --user "$(id -u):$(id -g)" -v "$identity:/run/identity:ro" "$image" /app/seal decrypt -i /run/identity
}

# 数据库：解密流直接交给 pg_restore，单事务；中途解密失败则整体回滚，新库保留供检查。
compose exec -T postgres createdb -U dtros -T template0 "$db"
unseal < "$dir/db.dump.age" |
  compose exec -T postgres pg_restore -U dtros --no-owner --no-acl --exit-on-error --single-transaction -d "$db"
compose exec -T postgres psql -X -q -v ON_ERROR_STOP=1 -U dtros -d "$db" < database/roles.sql > /dev/null

# 附件：解压到新卷，属主与权限与镜像中的附件目录一致。
# 先以 root（只保留 CHOWN）把空卷交给 65532，再以 65532、无任何能力解压，文件属主自然为运行用户。
docker volume create "$volume" > /dev/null
docker run --rm --network none --cap-drop ALL --cap-add CHOWN --security-opt no-new-privileges \
  --user 0:0 -v "$volume:/restore" "$image" sh -c 'chmod 700 /restore && chown 65532:65532 /restore'
unseal < "$dir/attachments.tar.age" |
  docker run --rm -i --network none --cap-drop ALL --security-opt no-new-privileges \
    -v "$volume:/restore" "$image" tar -C /restore -xf -

# 联合核对：每条 attachments 记录都要有同名文件且大小一致；孤立文件只计数。
expected=$(compose exec -T postgres psql -X -At -F ' ' -U dtros -d "$db" -c "SELECT object_key, size_bytes FROM attachments")
actual=$(docker run --rm --network none --read-only --cap-drop ALL -v "$volume:/r:ro" "$image" \
  sh -c 'cd /r && find . -maxdepth 1 -type f | while read -r f; do echo "${f#./} $(stat -c %s "$f")"; done')
report=$(awk -v actual="$actual" '
  BEGIN { n = split(actual, lines, "\n"); for (i = 1; i <= n; i++) if (split(lines[i], p, " ") == 2) { have[p[1]] = p[2]; files++ } }
  NF == 2 { records++; if (!($1 in have)) missing++; else if (have[$1] != $2) mismatch++; else matched++; seen[$1] = 1 }
  END { for (k in have) if (!(k in seen)) orphans++
        printf "records=%d files=%d matched=%d missing=%d size_mismatch=%d orphans=%d\n", records, files, matched, missing, mismatch, orphans
        exit ((missing + mismatch) > 0 ? 1 : 0) }' <<< "$expected") || { echo "attachments: $report" >&2; fail "attachment files do not match records (volume $volume kept for inspection)"; }
echo "attachments: $report"
echo "volume: $volume"

COMPOSE_ENV_FILES=$ENV_FILE sh scripts/verify-restore.sh "$db"
