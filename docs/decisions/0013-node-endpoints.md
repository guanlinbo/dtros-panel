# 0013 节点协议端点、证书、自有网站与限额

延续 [0012](0012-node.md)。一键安装后节点支持 VLESS+REALITY、Hysteria2、AnyTLS 与 Trojan，但订阅导出只认 nodes.endpoint 中的 trojan:// 地址，客户端只能手工配置。

## 决定

- 新增 node_endpoints（Goose 019），每节点每协议一行，只存客户端所需公开参数：地址、端口、SNI、REALITY 公钥与 short_id、flow、Hysteria2 混淆密码。私钥、证书指纹与代理凭证不入库。
- 节点在授权快照同步成功后，用 POST /node/endpoints 上报本机端点，内容变化或面板未确认时重报，面板在一个事务内整体替换该节点的行。REALITY 公钥由节点从私钥推导，节点本地不需另存公钥。
- 客户端地址优先使用节点声明的 DTROS_NODE_HOST（安装脚本 --host），否则取上报请求的来源地址，必须是公网单播地址。这样 NAT 后的云主机不再输出内网地址。面板经反代时依赖既有 X-Real-IP 信任配置。
- 证书只用公共 CA 签发，禁止自签名证书，导出配置禁止 skip-cert-verify、insecure 与证书指纹固定。节点启动时用系统根证书按 SNI 校验自己的证书，不通过即拒绝启动；面板要求 SNI 为域名。早期设计中的自签名指纹方案（mihomo fingerprint、sing-box certificate_public_key_sha256）已放弃，相关列未进入迁移。
- 一键安装必须提供解析到本机的节点域名（--host）。未自带证书时用 certbot standalone 经 HTTP-01 向 Let's Encrypt 申请（需放行 TCP 80），续期由 certbot 定时器完成，deploy hook 复制证书后执行 systemctl try-reload-or-restart，节点收到 SIGHUP 后让 sing-box 重载一次（实测 sing-box 1.14.10 本身也会监视证书文件，信号作为兜底）；节点进程内的网站与 Trojan 每 5 秒最多检查一次证书文件变化并自动加载。不再重启节点进程。
- REALITY 缺省“偷自己”：握手目标为节点在回环地址提供的自有静态网站（DTROS_NODE_SITE_LISTEN，使用节点域名真实证书，HTTP/2）。未通过 REALITY 认证的连接被转发到该网站，浏览器打开 https://节点域名 看到真实证书与正常网页。借用外部网站（--sni 指定或 auto 自动探测）保留为可选模式。网站只提供静态文件，不列目录，不跟随符号链接到目录外，不记录访客地址。
- 限额：rate_bps 由节点按订阅令牌桶执行，各协议共用；device_limit 按“同一订阅在本节点同时活动的客户端来源 IP 数”执行，各协议合计。Trojan 在准入时拒绝新地址；sing-box 承载的协议经本地桥接后丢失来源地址，节点每秒读取 sing-box Clash API（仅回环、随机密钥）连接表，按出站标签归属订阅，保留首次出现最早的地址，关闭其余连接。同一 NAT 后的多台设备计为一台，客户端换网时旧连接关闭前新地址可能被拒。
- 导出顺序按“REALITY 主力、Hysteria2 备用”：每个节点依次为 VLESS+REALITY、Hysteria2、AnyTLS、Trojan，选择组默认第一项即首个 REALITY。客户端指纹固定 chrome。
- Clash（mihomo）与 sing-box 输出全部四种协议。Surge 官方手册本次未能取得，不确认其 VLESS、AnyTLS 与 Hysteria2 字段，Surge 仍只输出 Trojan。mihomo 不支持 AnyTLS+REALITY，本设计的 AnyTLS 用普通 TLS，不受影响。
- 节点未上报端点时沿用 nodes.endpoint 的 trojan:// 解析，保持既有订阅兼容。

- UDP：sing-box 的 UDP 与 TCP 一样按 auth_user 路由到该订阅的桥接出站，桥接实现 SOCKS5 UDP ASSOCIATE。关联登记为一条 udp 流，随授权撤销、到期和设备超额关闭；每个数据报按目标执行端口白名单（TCP 与 UDP 共用，安装缺省 53,80,443）、公网地址检查与路由策略，域名解析缓存 1 分钟；只接收已发送过的目标地址的回包（地址受限），双向计量与限速；空闲 5 分钟或控制连接关闭即结束。Trojan 的 CMD 3 在 TLS 流内按帧（ATYP 地址 端口 长度 CRLF 载荷）传输，复用同一逐包授权与计量，关联按 Trojan 客户端来源地址计入设备；mihomo 导出为四种协议开启 udp。

- sing-box 重载会中断全部现有连接（实测）。只有订阅移除时不重载，授权由桥接立即收回；新增订阅或凭证变化才重载，同时清理已移除用户，最长 1 小时也会清理一次。

- Trojan 回落：配置网站目录时，Trojan 监听先在不消费数据的前提下检查开头是否为已知订阅的 56 位十六进制摘要与 CRLF，遇到非十六进制字符立即判定；不是有效请求的连接带着已缓冲字节交给进程内网站（明文 HTTP），浏览器与探测在 Trojan 端口看到与 443 相同的网站。Trojan 监听的 ALPN 只给 http/1.1。

## 后果

- 订阅中包含 Hysteria2 混淆密码，与代理凭证同属订阅者可见内容，随订阅拉取的设备限制与密钥轮换管理。
- 节点不再支持裸 IP 部署，必须有域名；没有域名或 80 端口不可达时只能自备公共 CA 证书。
- sing-box 承载协议的设备限额为事后关闭，超额连接最多存活约 1 秒；Clash API 只在回环地址监听，同机其他用户需持有随机密钥才能访问。
- 节点更换 REALITY 密钥后重新上报，客户端需重新拉取订阅。
