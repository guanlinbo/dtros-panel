#!/bin/sh
# DTROS 面板单机一键安装。在仓库根目录以 root 执行，适用于 Debian 12/13、Ubuntu 22.04/24.04（amd64、arm64）。
#
#   sudo sh scripts/install-panel.sh --domain panel.example.com --email ops@example.com \
#     --smtp-host smtp.example.com --smtp-from noreply@example.com --smtp-user noreply@example.com
#
# SMTP 口令从环境变量 DTROS_SMTP_PASSWORD 读取，未设置且在终端运行时提示输入，不经命令行参数传递。
# 可重复执行：已有 .env 中的密钥与口令保留不变，只更新域名与 SMTP 设置；已有管理员时跳过管理员创建。
set -eu

usage() {
  cat <<'EOF'
用法：sudo sh scripts/install-panel.sh --domain 域名 --email 邮箱 --smtp-host 主机 --smtp-from 发件地址 [选项]

必填：
  --domain 域名          面板域名，须已解析到本机公网地址
  --email 邮箱           Let's Encrypt 联系邮箱
  --smtp-host 主机       SMTP 服务器（须支持 STARTTLS，默认端口 587）
  --smtp-from 地址       发件地址

选项：
  --smtp-port 端口       默认 587。不支持 465 隐式 TLS
  --smtp-user 用户名     SMTP 登录名，口令取环境变量 DTROS_SMTP_PASSWORD
  --tls-internal         使用 Caddy 内部 CA 代替 Let's Encrypt，仅供测试，浏览器会提示不受信任
  --skip-docker          不安装 Docker（已自行安装 Docker Engine 与 Compose 插件）
  --skip-admin           不创建首个管理员
  --skip-build           不构建镜像，使用已有的 DTROS_IMAGE 与 DTROS_WEB_IMAGE（默认 dtros-panel:dev、dtros-web:dev）
  -h, --help             显示帮助
EOF
}

fail() {
  echo "错误：$*" >&2
  exit 1
}

DOMAIN='' EMAIL='' SMTP_HOST='' SMTP_FROM='' SMTP_PORT=587 SMTP_USER='' TLS_INTERNAL=0 SKIP_DOCKER=0 SKIP_ADMIN=0 SKIP_BUILD=0
# Compose 项目名，默认 dtros-panel；同机并行演练时可用 DTROS_COMPOSE_PROJECT 指定其他名称，避免复用已有数据卷。
PROJECT=${DTROS_COMPOSE_PROJECT:-dtros-panel}
while [ $# -gt 0 ]; do
  case "$1" in
    --domain) DOMAIN=${2:-}; shift 2 ;;
    --email) EMAIL=${2:-}; shift 2 ;;
    --smtp-host) SMTP_HOST=${2:-}; shift 2 ;;
    --smtp-from) SMTP_FROM=${2:-}; shift 2 ;;
    --smtp-port) SMTP_PORT=${2:-}; shift 2 ;;
    --smtp-user) SMTP_USER=${2:-}; shift 2 ;;
    --tls-internal) TLS_INTERNAL=1; shift ;;
    --skip-docker) SKIP_DOCKER=1; shift ;;
    --skip-admin) SKIP_ADMIN=1; shift ;;
    --skip-build) SKIP_BUILD=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; fail "未知参数 $1" ;;
  esac
done

# 只接受普通 DNS 名称与邮箱，避免写入 .env 或 Caddyfile 时被解释。
valid_domain() {
  printf '%s' "$1" | grep -Eq '^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$'
}
valid_email() {
  printf '%s' "$1" | grep -Eq '^[A-Za-z0-9._%+-]{1,64}@([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$'
}
valid_domain "$DOMAIN" || fail "--domain 须为域名，例如 panel.example.com"
valid_email "$EMAIL" || fail "--email 无效"
valid_domain "$SMTP_HOST" || fail "--smtp-host 须为域名"
valid_email "$SMTP_FROM" || fail "--smtp-from 无效"
case "$SMTP_PORT" in ''|*[!0-9]*) fail "--smtp-port 须为数字" ;; esac
[ "$SMTP_PORT" -ge 1 ] && [ "$SMTP_PORT" -le 65535 ] || fail "--smtp-port 超出范围"
[ "$SMTP_PORT" != 465 ] || fail "不支持 465 隐式 TLS，请使用 587 STARTTLS"
[ -z "$SMTP_USER" ] || printf '%s' "$SMTP_USER" | grep -Eq '^[A-Za-z0-9._%+@-]{1,128}$' || fail "--smtp-user 含不支持的字符"

[ "$(id -u)" = 0 ] || fail "请以 root 运行"
[ -f compose.yaml ] && [ -f compose.prod.yaml ] && [ -f database/roles.sql ] || fail "请在 DTROS 面板仓库根目录运行"
command -v apt-get >/dev/null || fail "仅支持 Debian 与 Ubuntu"
case "$(uname -m)" in x86_64|aarch64) ;; *) fail "仅支持 amd64 与 arm64" ;; esac

SMTP_PASSWORD=${DTROS_SMTP_PASSWORD:-}
if [ -n "$SMTP_USER" ] && [ -z "$SMTP_PASSWORD" ]; then
  [ -t 0 ] || fail "设置了 --smtp-user 时须提供 DTROS_SMTP_PASSWORD"
  printf 'SMTP 口令（不回显）：'
  stty -echo
  IFS= read -r SMTP_PASSWORD || true
  stty echo
  echo
  [ -n "$SMTP_PASSWORD" ] || fail "SMTP 口令为空"
fi
# .env 中以单引号保存（Compose 按字面读取），因此只禁止换行与单引号。
case "$SMTP_PASSWORD" in *"
"*|*"'"*) fail "SMTP 口令不能包含换行或单引号" ;; esac

echo "==> 检查端口"
for port in 80 443; do
  if ss -Hltn "sport = :$port" 2>/dev/null | grep -q .; then
    docker ps --format '{{.Names}}' 2>/dev/null | grep -q "^$PROJECT-caddy" || fail "TCP $port 已被占用"
  fi
done

if [ "$SKIP_DOCKER" = 0 ] && ! docker compose version >/dev/null 2>&1; then
  echo "==> 从 Docker 官方 apt 源安装 Docker Engine 与 Compose 插件"
  # shellcheck source=/dev/null
  . /etc/os-release
  case "$ID" in debian|ubuntu) ;; *) fail "不支持的发行版 $ID" ;; esac
  apt-get update -q
  apt-get install -y -q ca-certificates curl
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL "https://download.docker.com/linux/$ID/gpg" -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/$ID ${VERSION_CODENAME:?} stable" \
    > /etc/apt/sources.list.d/docker.list
  apt-get update -q
  apt-get install -y -q docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
  systemctl enable --now docker
fi
docker compose version >/dev/null 2>&1 || fail "未找到 docker compose"
command -v openssl >/dev/null || { apt-get update -q && apt-get install -y -q openssl; }

echo "==> 生成或更新 .env"
umask 077
[ -f .env ] || : > .env
chmod 600 .env
# set_env 覆盖或追加一项，值加单引号由 Compose 按字面读取。值已校验，不含换行与单引号。
set_env() {
  tmp=$(mktemp .env.XXXXXX)
  grep -v "^$1=" .env > "$tmp" || true
  printf "%s='%s'\n" "$1" "$2" >> "$tmp"
  mv "$tmp" .env
}
# keep_env 仅在缺少该项时生成随机值，已有密钥绝不覆盖。
keep_env() {
  grep -q "^$1=." .env || set_env "$1" "$2"
}
keep_env POSTGRES_PASSWORD "$(openssl rand -hex 24)"
keep_env DTROS_AUTH_KEYS "$(openssl rand -hex 32)"
keep_env DTROS_DB_MIGRATE_PASSWORD "$(openssl rand -hex 24)"
keep_env DTROS_DB_API_PASSWORD "$(openssl rand -hex 24)"
keep_env DTROS_DB_WORKER_PASSWORD "$(openssl rand -hex 24)"
set_env PANEL_DOMAIN "$DOMAIN"
if [ "$TLS_INTERNAL" = 1 ]; then set_env PANEL_TLS internal; else set_env PANEL_TLS "$EMAIL"; fi
set_env DTROS_SMTP_HOST "$SMTP_HOST"
set_env DTROS_SMTP_PORT "$SMTP_PORT"
set_env DTROS_SMTP_FROM "$SMTP_FROM"
set_env DTROS_SMTP_USER "$SMTP_USER"
set_env DTROS_SMTP_PASSWORD "$SMTP_PASSWORD"
# 已存在的 COMPOSE_FILE 会被 docker compose 读取，固定为生产组合。
set_env COMPOSE_FILE compose.yaml:compose.prod.yaml
umask 022

printf '%s' "$PROJECT" | grep -Eq '^[a-z0-9][a-z0-9_-]{0,62}$' || fail "DTROS_COMPOSE_PROJECT 无效"
compose() { docker compose -p "$PROJECT" "$@"; }

if [ "$SKIP_BUILD" = 0 ]; then
  echo "==> 构建镜像（首次约需数分钟）"
  compose build migrate caddy
fi
echo "==> 启动服务"
compose up -d --wait api worker caddy

if [ "$SKIP_ADMIN" = 0 ]; then
  admins=$(compose exec -T postgres psql -X -At -U dtros -d dtros -c "SELECT count(*) FROM admins")
  if [ "$admins" != 0 ]; then
    echo "==> 已有管理员，跳过创建"
  elif [ ! -t 0 ]; then
    echo "==> 非交互运行，跳过管理员创建。之后在终端重新执行本脚本即可创建。"
  else
    echo "==> 创建首个管理员（拥有全部权限）"
    printf '管理员邮箱：'
    IFS= read -r ADMIN_EMAIL
    valid_email "$ADMIN_EMAIL" || fail "邮箱无效"
    ADMIN_PASSWORD=$(openssl rand -base64 18 | tr -d '/+=' | cut -c1-20)
    # TOTP：20 字节随机密钥，Base32 无填充，30 秒、6 位、SHA-1。
    TOTP_SECRET=$(openssl rand 20 | base32 | tr -d '=\n')
    URI="otpauth://totp/DTROS:${ADMIN_EMAIL}?secret=${TOTP_SECRET}&issuer=DTROS&algorithm=SHA1&digits=6&period=30"
    command -v qrencode >/dev/null || apt-get install -y -q qrencode >/dev/null 2>&1 || true
    echo "用验证器（Google Authenticator、1Password 等）扫描二维码，或手动输入密钥："
    if command -v qrencode >/dev/null; then qrencode -t ansiutf8 "$URI"; fi
    echo "  密钥：$TOTP_SECRET"
    printf '输入验证器当前显示的 6 位动态码：'
    IFS= read -r OTP
    printf '%s' "$OTP" | grep -Eq '^[0-9]{6}$' || fail "动态码须为 6 位数字"
    # 经标准输入交给容器，不写入磁盘，也不出现在命令行参数中。
    if ! printf '{"email":"%s","password":"%s","totp_secret":"%s","otp":"%s"}' "$ADMIN_EMAIL" "$ADMIN_PASSWORD" "$TOTP_SECRET" "$OTP" |
      compose exec -T api /app/admin >/dev/null; then
      fail "管理员创建失败：检查动态码是否过期后重新运行本脚本"
    fi
    echo
    echo "管理员已创建。请立即保存以下登录信息，它只显示这一次："
    echo "  邮箱：$ADMIN_EMAIL"
    echo "  密码：$ADMIN_PASSWORD"
    echo "  TOTP 密钥：$TOTP_SECRET（已在验证器中）"
  fi
fi

cat <<EOF

DTROS 面板已安装。
  用户入口     https://$DOMAIN/
  管理员登录   https://$DOMAIN/admin/login
  防火墙放行   TCP 80、443，UDP 443（HTTP/3）
  配置文件     $(pwd)/.env（权限 600，含全部密钥，备份时与数据库分开保管）
  查看状态     docker compose -p $PROJECT ps
  备份数据库   sh scripts/backup.sh /安全目录/dtros-\$(date +%F).dump
  升级         git pull 后重新运行本脚本
EOF
[ "$TLS_INTERNAL" = 1 ] && echo "  注意：使用了内部 CA，浏览器会提示证书不受信任，仅供测试。"
exit 0
