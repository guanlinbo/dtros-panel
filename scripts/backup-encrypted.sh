#!/usr/bin/env bash
# 加密备份数据库与附件，见决策 0019。在仓库根目录执行：bash scripts/backup-encrypted.sh 输出目录
# 公钥取 DTROS_BACKUP_RECIPIENTS（环境变量，或 env 文件中的同名项），只接受 age1pq1… 后量子公钥。
# 明文不落盘：pg_dump 与附件 tar 经管道交给无网络的一次性容器加密。输出目录内只有密文与 manifest。
# DTROS_ENV_FILE 指定 env 文件（默认 .env），COMPOSE_PROJECT_NAME 指定项目，DTROS_BACKUP_KEEP 为保留份数（默认 14）。
set -euo pipefail
out=${1:?指定备份输出目录}
ENV_FILE=${DTROS_ENV_FILE:-.env}
fail() { echo "backup: $*" >&2; exit 2; }
[ -f compose.yaml ] || fail "run from the repository root"
[ -f "$ENV_FILE" ] || fail "$ENV_FILE not found"
compose() { docker compose --env-file "$ENV_FILE" "$@"; }

recipients=${DTROS_BACKUP_RECIPIENTS:-}
if [ -z "$recipients" ]; then
  recipients=$(sed -n 's/^DTROS_BACKUP_RECIPIENTS=//p' "$ENV_FILE" | tail -n 1 | tr -d "'\"")
fi
[ -n "$recipients" ] || fail "DTROS_BACKUP_RECIPIENTS not set"
export DTROS_BACKUP_RECIPIENTS=$recipients
keep=${DTROS_BACKUP_KEEP:-14}
case "$keep" in ''|*[!0-9]*) fail "DTROS_BACKUP_KEEP must be 1..1000" ;; esac
[ "$keep" -ge 1 ] && [ "$keep" -le 1000 ] || fail "DTROS_BACKUP_KEEP must be 1..1000"

api=$(compose ps -q api)
[ -n "$api" ] || fail "api container is not running"
image=$(docker inspect -f '{{.Image}}' "$api")
# 加密在无网络、只读、无能力的一次性容器中进行，公钥经环境变量传入。
seal() {
  docker run --rm -i --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
    -e DTROS_BACKUP_RECIPIENTS "$image" /app/seal "$@"
}
# 先确认公钥可用，避免导出后才发现配置错误。
seal encrypt < /dev/null > /dev/null || fail "invalid DTROS_BACKUP_RECIPIENTS"

umask 077
mkdir -p "$out"
ts=$(date -u +%Y%m%dT%H%M%SZ)
[ ! -e "$out/$ts" ] || fail "$out/$ts already exists"
tmp=$(mktemp -d "$out/.partial-$ts.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

version=$(compose exec -T postgres psql -X -At -U dtros -d dtros -c "SELECT max(version_id) FROM goose_db_version WHERE is_applied")
# 先导出数据库再打包附件：已提交记录引用的附件不会被删除，附件包因此覆盖导出中引用的全部文件。
compose exec -T postgres pg_dump -U dtros -d dtros -Fc | seal encrypt > "$tmp/db.dump.age"
compose exec -T api tar -C /var/lib/dtros/attachments -cf - . | seal encrypt > "$tmp/attachments.tar.age"
{
  echo "created $ts"
  echo "schema_version $version"
  for f in db.dump.age attachments.tar.age; do
    echo "file $f $(stat -c %s "$tmp/$f") $(sha256sum "$tmp/$f" | cut -d ' ' -f 1)"
  done
} > "$tmp/manifest"
mv "$tmp" "$out/$ts"
trap - EXIT

# 保留最近 keep 份，只删除名称符合时间戳格式的子目录。
find "$out" -mindepth 1 -maxdepth 1 -type d -regextype posix-extended -regex '.*/[0-9]{8}T[0-9]{6}Z' -printf '%f\n' |
  sort | head -n "-$keep" | while read -r old; do rm -rf -- "${out:?}/$old"; done
echo "$out/$ts"
