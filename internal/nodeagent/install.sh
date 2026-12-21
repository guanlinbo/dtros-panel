#!/usr/bin/env bash
# DTROS 节点一键安装。由面板在添加节点或轮换凭证时给出命令：
#   curl -fsSL https://面板/api/v1/node/install.sh | sudo DTROS_NODE_TOKEN=... bash -s -- --panel https://面板 --id 节点ID
# 令牌只经环境变量传给 enroll 子命令，换发后安装命令中的令牌失效。重复执行会保留 REALITY 密钥与混淆密码。
# 节点必须有指向本机的域名（--host）。证书只用公共 CA 签发：未提供 --cert/--key 时用 certbot 向 Let's Encrypt
# 申请（需放行 TCP 80），禁止自签名证书，导出的客户端配置不跳过证书校验。
# 默认开启 VLESS+REALITY（主力，TCP 443）、Hysteria2（备用，UDP 443）与 AnyTLS（TCP 9443）。REALITY 的握手目标是
# 本机回环上的自有网站：浏览器打开 https://节点域名 看到真实证书与正常网页。Trojan 需 --trojan 显式开启，认证失败回落到同一网站。
set -euo pipefail
umask 077

SINGBOX_VERSION=1.14.10
SINGBOX_SHA256_amd64=735c69efe07748af75f29ab5cb6c75b233980cc8591cb8439b037e2d1d1d00ef
SINGBOX_SHA256_arm64=93eb704158172adbc85b44670a3dc547db43efd4613a99400e84fdc079de7578

PANEL="" ID="" HOST="" SNI="" PORTS="53,80,443" CERT="" KEY="" EMAIL="" SITE_SRC="" HY2=1 HY2_OBFS=0 ANYTLS=1 TROJAN=0
VLESS_PORT=443 HY2_PORT=443 ANYTLS_PORT=9443 TROJAN_PORT=8443 SITE_PORT=10443

CONF=/etc/dtros-node
STATE=/var/lib/dtros-node
LIB=/usr/local/lib/dtros-node
BIN=/usr/local/bin/dtros-node
UNIT=/etc/systemd/system/dtros-node.service
SVC_USER=dtros-node
SITE=/usr/local/share/dtros-node/site
HOOK=/etc/letsencrypt/renewal-hooks/deploy/dtros-node.sh

die() {
  echo "错误：$*" >&2
  exit 1
}

usage() {
  cat <<'USAGE'
用法：DTROS_NODE_TOKEN=<令牌> install.sh --panel https://面板 --id <节点ID> --host <节点域名> [选项]
  --host <域名>          必填。已解析到本机的节点域名，用作客户端地址、证书名与自有网站
  --cert <文件> --key <文件>
                         公共 CA 签发的节点域名证书（含中间证书）。缺省用 certbot 自动申请并续期
  --email <邮箱>         certbot 注册邮箱，用于到期提醒，可不填
  --site-dir <目录>      自有网站内容（含 index.html），缺省生成一个简单主页
  --sni <域名>|auto      改为借用外部网站做 REALITY 伪装（auto 为自动探测选择）。缺省 self，
                         即本机自有网站，首次选定后重复执行沿用
  --no-hy2               不开启 Hysteria2
  --hy2-obfs             Hysteria2 开启 salamander 混淆
  --no-anytls            不开启 AnyTLS
  --trojan               开启 Trojan（认证失败回落到自有网站）
  --vless-port <端口>    VLESS+REALITY TCP 端口，缺省 443
  --hy2-port <端口>      Hysteria2 UDP 端口，缺省 443
  --anytls-port <端口>   AnyTLS TCP 端口，缺省 9443
  --trojan-port <端口>   Trojan TCP 端口，缺省 8443
  --site-port <端口>     自有网站的本机回环端口，缺省 10443
  --ports <列表>         允许访问的目标端口（TCP 与 UDP 共用），缺省 53,80,443
USAGE
  exit 1
}

while [ $# -gt 0 ]; do
  case "$1" in
    --no-hy2) HY2=0; shift; continue ;;
    --hy2-obfs) HY2_OBFS=1; shift; continue ;;
    --no-anytls) ANYTLS=0; shift; continue ;;
    --trojan) TROJAN=1; shift; continue ;;
  esac
  [ $# -ge 2 ] || usage
  case "$1" in
    --panel) PANEL=$2 ;;
    --id) ID=$2 ;;
    --host) HOST=$2 ;;
    --sni) SNI=$2 ;;
    --cert) CERT=$2 ;;
    --key) KEY=$2 ;;
    --email) EMAIL=$2 ;;
    --site-dir) SITE_SRC=$2 ;;
    --vless-port) VLESS_PORT=$2 ;;
    --hy2-port) HY2_PORT=$2 ;;
    --anytls-port) ANYTLS_PORT=$2 ;;
    --trojan-port) TROJAN_PORT=$2 ;;
    --site-port) SITE_PORT=$2 ;;
    --ports) PORTS=$2 ;;
    *) usage ;;
  esac
  shift 2
done

[ "$(id -u)" = 0 ] || die "需要 root 权限运行"
command -v systemctl >/dev/null || die "需要 systemd"
for tool in curl tar sha256sum install useradd shuf sort; do
  command -v "$tool" >/dev/null || die "缺少 $tool"
done
case "$(uname -m)" in
  x86_64 | amd64) ARCH=amd64 ;;
  aarch64 | arm64) ARCH=arm64 ;;
  *) die "不支持的架构 $(uname -m)" ;;
esac

[[ $PANEL =~ ^https://[A-Za-z0-9.-]+(:[0-9]{1,5})?/?$ ]] || die "--panel 必须是 https:// 开头的面板地址"
PANEL=${PANEL%/}
[[ $ID =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]] || die "--id 必须是节点 UUID"
HOST=${HOST,,}
[[ $HOST =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]] || die "--host 必须是解析到本机的域名（不支持 IP）"
SNI=${SNI,,}
[ -z "$SNI" ] || [ "$SNI" = self ] || [ "$SNI" = auto ] || [[ $SNI =~ ^[a-z0-9.-]+\.[a-z]{2,}$ ]] || die "--sni 格式错误"
[ -z "$EMAIL" ] || [[ $EMAIL =~ ^[^[:space:]@]+@[^[:space:]@]+$ ]] || die "--email 格式错误"
[ -z "$SITE_SRC" ] || [ -s "$SITE_SRC/index.html" ] || die "--site-dir 中缺少 index.html"
[[ $PORTS =~ ^[0-9]+(,[0-9]+)*$ ]] || die "--ports 格式错误"
for p in "$VLESS_PORT" "$HY2_PORT" "$ANYTLS_PORT" "$TROJAN_PORT" "$SITE_PORT"; do
  [[ $p =~ ^[0-9]+$ ]] && [ "$p" -ge 1 ] && [ "$p" -le 65535 ] || die "端口 $p 无效"
done
if [ -n "$CERT$KEY" ]; then
  [ -s "$CERT" ] && [ -s "$KEY" ] || die "--cert 与 --key 必须同时提供且文件存在"
fi
[ "$VLESS_PORT" != "$ANYTLS_PORT" ] && [ "$VLESS_PORT" != "$TROJAN_PORT" ] && [ "$ANYTLS_PORT" != "$TROJAN_PORT" ] ||
  die "VLESS、AnyTLS、Trojan 的 TCP 端口不能相同"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# 伪装站点候选：支持 TLS 1.3 与 H2 的常见大型网站，覆盖多个地区与 CDN。握手耗时近似反映与 VPS 的距离，
# 在最快的 3 个中随机选取，避免所有节点集中到同一个站点。
CANDIDATES=(
  www.amazon.com www.ebay.com www.paypal.com www.yahoo.com www.wikipedia.org www.mozilla.org
  www.python.org www.samsung.com www.sony.com www.nvidia.com www.intel.com www.oracle.com
  www.adobe.com www.spotify.com www.booking.com www.bbc.co.uk www.cisco.com www.dell.com
  www.lenovo.com www.asus.com www.hp.com www.ikea.com www.airbnb.com www.zoom.us
  www.amazon.co.jp www.rakuten.co.jp www.yahoo.co.jp www.naver.com www.shopee.sg www.lazada.sg
  www.zalando.de www.otto.de www.lemonde.fr www.bol.com www.allegro.pl www.mercadolibre.com
)

# probe 输出“握手秒数 主机”，不满足 TLS 1.3 + H2 或证书无效时不输出。
probe() {
  local out
  out=$(curl -sS --max-time 5 --tlsv1.3 --http2 -o /dev/null -w '%{http_version} %{time_appconnect}' "https://$1/" 2>/dev/null) || return 0
  [ "${out%% *}" = 2 ] && echo "${out#* } $1"
  return 0
}

if [ -z "$SNI" ] && [ -s "$CONF/reality.sni" ]; then
  SNI=$(cat "$CONF/reality.sni")
fi
[ -n "$SNI" ] || SNI=self
if [ "$SNI" = self ]; then
  echo "==> REALITY 使用本机自有网站（$HOST）"
elif [ "$SNI" = auto ]; then
  echo "==> 自动选择 REALITY 伪装站点（探测 ${#CANDIDATES[@]} 个候选）"
  for host in "${CANDIDATES[@]}"; do
    probe "$host" >"$TMP/sni.$host" &
  done
  wait
  SNI=$(cat "$TMP"/sni.* | sort -n | head -n 3 | shuf -n 1 | cut -d' ' -f2 || true)
  [ -n "$SNI" ] || die "没有可用的伪装站点，请检查本机外网连通性或用 --sni 指定"
  echo "    选定 $SNI"
else
  echo "==> 检查伪装站点 $SNI"
  [ -n "$(probe "$SNI")" ] || die "$SNI 不支持 TLS 1.3 + H2、证书无效或本机无法访问，请换一个伪装站点"
fi

echo "==> 下载节点程序（$ARCH）"
curl -fsSL --proto '=https' "$PANEL/api/v1/node/dist/$ARCH" -o "$TMP/dtros-node"
systemctl stop dtros-node 2>/dev/null || true
install -m 0755 "$TMP/dtros-node" "$BIN"

if [ "$("$LIB/sing-box" version 2>/dev/null | head -n1)" != "sing-box version $SINGBOX_VERSION" ]; then
  echo "==> 下载 sing-box $SINGBOX_VERSION 并校验摘要"
  NAME="sing-box-$SINGBOX_VERSION-linux-$ARCH"
  curl -fsSL --proto '=https' "https://github.com/SagerNet/sing-box/releases/download/v$SINGBOX_VERSION/$NAME.tar.gz" -o "$TMP/sb.tar.gz"
  case "$ARCH" in
    amd64) SUM=$SINGBOX_SHA256_amd64 ;;
    arm64) SUM=$SINGBOX_SHA256_arm64 ;;
  esac
  echo "$SUM  $TMP/sb.tar.gz" | sha256sum -c --quiet - || die "sing-box 摘要不匹配"
  tar -xzf "$TMP/sb.tar.gz" -C "$TMP"
  install -d -m 0755 "$LIB"
  install -m 0755 "$TMP/$NAME/sing-box" "$LIB/sing-box"
fi
SB="$LIB/sing-box"

id "$SVC_USER" >/dev/null 2>&1 || useradd --system --home-dir "$STATE" --shell /usr/sbin/nologin "$SVC_USER"
install -d -m 0750 -o root -g "$SVC_USER" "$CONF"
install -d -m 0700 -o "$SVC_USER" -g "$SVC_USER" "$STATE"
echo "$SNI" >"$CONF/reality.sni"

if [ -n "${DTROS_NODE_TOKEN:-}" ]; then
  echo "==> 换发节点令牌"
  DTROS_NODE_PANEL="$PANEL" DTROS_NODE_TOKEN_FILE="$CONF/token" DTROS_NODE_TOKEN="$DTROS_NODE_TOKEN" "$BIN" enroll
  unset DTROS_NODE_TOKEN
elif [ ! -s "$CONF/token" ]; then
  die "缺少 DTROS_NODE_TOKEN，请复制面板给出的完整命令"
fi

# install_cert 把证书与私钥装入配置目录，仅 root 与服务用户可读。
install_cert() {
  install -m 0640 -o root -g "$SVC_USER" "$1" "$CONF/cert.pem.new"
  install -m 0640 -o root -g "$SVC_USER" "$2" "$CONF/key.pem.new"
  mv -f "$CONF/key.pem.new" "$CONF/key.pem"
  mv -f "$CONF/cert.pem.new" "$CONF/cert.pem"
}
if [ -n "$CERT" ]; then
  echo "==> 安装域名证书"
  install_cert "$CERT" "$KEY"
  echo "自备证书需自行续期，续期后重新执行本脚本或替换 $CONF/cert.pem 与 key.pem 并重启 dtros-node" >&2
else
  if ! command -v certbot >/dev/null; then
    echo "==> 安装 certbot"
    if command -v apt-get >/dev/null; then
      DEBIAN_FRONTEND=noninteractive apt-get install -y -qq certbot >/dev/null
    elif command -v dnf >/dev/null; then
      dnf install -y -q certbot >/dev/null
    else
      die "无法安装 certbot，请用 --cert/--key 提供证书"
    fi
  fi
  echo "==> 申请 Let's Encrypt 证书（$HOST，需放行 TCP 80）"
  install -d -m 0755 "$(dirname "$HOOK")"
  cat >"$HOOK" <<HOOKEOF
#!/bin/sh
# certbot 续期 $HOST 后更新 DTROS 节点证书并通知节点重载，sing-box 重新读取证书，节点自有网站与 Trojan 自动加载。
set -e
case " \$RENEWED_DOMAINS " in *" $HOST "*) ;; *) exit 0 ;; esac
install -m 0640 -o root -g $SVC_USER "\$RENEWED_LINEAGE/fullchain.pem" "$CONF/cert.pem.new"
install -m 0640 -o root -g $SVC_USER "\$RENEWED_LINEAGE/privkey.pem" "$CONF/key.pem.new"
mv -f "$CONF/key.pem.new" "$CONF/key.pem"
mv -f "$CONF/cert.pem.new" "$CONF/cert.pem"
systemctl try-reload-or-restart dtros-node
HOOKEOF
  chmod 0755 "$HOOK"
  ACCOUNT=(--register-unsafely-without-email)
  [ -n "$EMAIL" ] && ACCOUNT=(--email "$EMAIL")
  certbot certonly --standalone --preferred-challenges http --non-interactive --agree-tos --keep-until-expiring \
    "${ACCOUNT[@]}" --cert-name "$HOST" -d "$HOST" >/dev/null || die "证书申请失败：确认 $HOST 已解析到本机且 TCP 80 可从公网访问"
  install_cert "/etc/letsencrypt/live/$HOST/fullchain.pem" "/etc/letsencrypt/live/$HOST/privkey.pem"
fi
rm -f "$CONF/cert.kind"

# 自有网站始终部署：self 模式下作 REALITY 握手目标，Trojan 认证失败也回落到它。
{
  echo "==> 部署自有网站"
  install -d -m 0755 "$SITE"
  if [ -n "$SITE_SRC" ]; then
    cp -R "$SITE_SRC"/. "$SITE"/
  elif [ ! -s "$SITE/index.html" ]; then
    NAME=${HOST%%.*}
    cat >"$SITE/index.html" <<HTML
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>$NAME</title>
<style>body{font:16px/1.6 system-ui,sans-serif;max-width:40rem;margin:4rem auto;padding:0 1rem;color:#222}a{color:#0b57d0}</style>
</head>
<body>
<h1>$NAME</h1>
<p>Personal notes and small projects. Nothing here yet — check back later.</p>
<p><a href="mailto:hello@$HOST">hello@$HOST</a></p>
</body>
</html>
HTML
  fi
  chmod -R u=rwX,go=rX "$SITE"
}

if [ ! -s "$CONF/reality.key" ]; then
  echo "==> 生成 REALITY 密钥"
  PAIR=$("$SB" generate reality-keypair)
  echo "$PAIR" | sed -n 's/^PrivateKey: *//p' >"$CONF/reality.key"
  echo "$PAIR" | sed -n 's/^PublicKey: *//p' >"$CONF/reality.pub"
  "$SB" generate rand --hex 8 >"$CONF/reality.sid"
fi
PRIVATE_KEY=$(cat "$CONF/reality.key")
PUBLIC_KEY=$(cat "$CONF/reality.pub")
SHORT_ID=$(cat "$CONF/reality.sid")
if [ "$HY2_OBFS" = 1 ] && [ ! -s "$CONF/hy2.obfs" ]; then
  "$SB" generate rand --hex 16 >"$CONF/hy2.obfs"
fi
HY2_OBFS_PASSWORD=""
[ "$HY2_OBFS" = 1 ] && HY2_OBFS_PASSWORD=$(cat "$CONF/hy2.obfs")

REALITY_NAME=$SNI HANDSHAKE=$SNI HANDSHAKE_PORT=443
if [ "$SNI" = self ]; then
  REALITY_NAME=$HOST HANDSHAKE=127.0.0.1 HANDSHAKE_PORT=$SITE_PORT
fi
{
  printf '{\n  "vless_reality": {"port": %s, "server_name": "%s", "handshake_server": "%s", "handshake_port": %s, "private_key": "%s", "short_ids": ["%s"]}' \
    "$VLESS_PORT" "$REALITY_NAME" "$HANDSHAKE" "$HANDSHAKE_PORT" "$PRIVATE_KEY" "$SHORT_ID"
  if [ "$HY2" = 1 ]; then
    printf ',\n  "hysteria2": {"port": %s, "obfs_password": "%s"}' "$HY2_PORT" "$HY2_OBFS_PASSWORD"
  fi
  if [ "$ANYTLS" = 1 ]; then
    printf ',\n  "anytls": {"port": %s}' "$ANYTLS_PORT"
  fi
  printf '\n}\n'
} >"$CONF/protocols.json"

LISTEN="" SITE_LISTEN="" SITE_DIR=""
[ "$TROJAN" = 1 ] && LISTEN=":$TROJAN_PORT"
SITE_DIR=$SITE
[ "$SNI" = self ] && SITE_LISTEN="127.0.0.1:$SITE_PORT"
cat >"$CONF/node.env" <<ENV
DTROS_NODE_PANEL=$PANEL
DTROS_NODE_ID=$ID
DTROS_NODE_HOST=$HOST
DTROS_NODE_SITE_LISTEN=$SITE_LISTEN
DTROS_NODE_SITE_DIR=$SITE_DIR
DTROS_NODE_LISTEN=$LISTEN
DTROS_NODE_TOKEN_FILE=$CONF/token
DTROS_NODE_CERT=$CONF/cert.pem
DTROS_NODE_KEY=$CONF/key.pem
DTROS_NODE_STATE_DIR=$STATE
DTROS_NODE_SINGBOX=$SB
DTROS_NODE_PROTOCOLS_FILE=$CONF/protocols.json
DTROS_NODE_PORTS=$PORTS
ENV

for f in token cert.pem key.pem reality.key reality.pub reality.sid reality.sni hy2.obfs protocols.json node.env; do
  [ -e "$CONF/$f" ] || continue
  chown root:"$SVC_USER" "$CONF/$f"
  chmod 0640 "$CONF/$f"
done

cat >"$UNIT" <<UNIT
[Unit]
Description=DTROS node
After=network-online.target
Wants=network-online.target

[Service]
User=$SVC_USER
Group=$SVC_USER
EnvironmentFile=$CONF/node.env
ExecStart=$BIN
ExecReload=/bin/kill -HUP \$MAINPID
Restart=always
RestartSec=5
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=$STATE
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT

systemctl daemon-reload
systemctl enable --now dtros-node >/dev/null
sleep 3
systemctl is-active --quiet dtros-node || die "服务未能启动，查看：journalctl -u dtros-node -n 50"

TCP_PORTS="$VLESS_PORT"
[ -z "$CERT" ] && TCP_PORTS="80（证书申请与续期）、$TCP_PORTS"
[ "$ANYTLS" = 1 ] && TCP_PORTS="$TCP_PORTS、$ANYTLS_PORT"
[ "$TROJAN" = 1 ] && TCP_PORTS="$TCP_PORTS、$TROJAN_PORT"
UDP_NOTE=""
[ "$HY2" = 1 ] && UDP_NOTE="，UDP $HY2_PORT"
echo
echo "DTROS 节点已安装并启动。"
echo "  服务状态    systemctl status dtros-node"
echo "  日志        journalctl -u dtros-node -f"
echo "  防火墙放行  TCP $TCP_PORTS$UDP_NOTE"
[ "$SNI" = self ] && echo "  自有网站    https://$HOST/（内容在 $SITE，可替换）"
echo
echo "节点已向面板上报协议端点，用户重新拉取订阅即可获得以下协议（证书由公共 CA 签发，客户端正常校验）："
echo "  地址            $HOST"
echo "  VLESS+REALITY   主力。端口 $VLESS_PORT，SNI $REALITY_NAME，公钥 $PUBLIC_KEY，short_id $SHORT_ID，flow xtls-rprx-vision，uTLS chrome"
if [ "$HY2" = 1 ]; then
  NOTE=""
  [ -n "$HY2_OBFS_PASSWORD" ] && NOTE="，salamander 混淆密码 $HY2_OBFS_PASSWORD"
  echo "  Hysteria2       备用。UDP 端口 $HY2_PORT，SNI $HOST$NOTE"
fi
[ "$ANYTLS" = 1 ] && echo "  AnyTLS          端口 $ANYTLS_PORT，SNI $HOST"
[ "$TROJAN" = 1 ] && echo "  Trojan          端口 $TROJAN_PORT，SNI $HOST（认证失败回落到自有网站）"
exit 0
