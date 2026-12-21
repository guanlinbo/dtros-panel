# 节点、访问路由与流量接入

Phase 6 交付面板侧的节点管理、节点协议、路由发布与流量结算。cmd/node 提供独立节点程序，见下文[节点程序](#节点程序)。设计依据见 [决策 0006](decisions/0006-nodes.md) 与 [决策 0012](decisions/0012-node.md)。

## 管理端

所有写操作需要 nodes.manage 或 routing.manage 权限，请求体带 otp 字段，在同一事务内写审计。owner 角色由迁移 013 授予这两项权限。

|操作|路径|说明|
|---|---|---|
|登记节点|POST /admin/nodes|region 为 ISO 3166-1 alpha-2，multiplier_bps 0 至 1000000。返回节点 ID 与 token，令牌只展示一次|
|节点列表|GET /admin/nodes|含状态、最后心跳、倍率和所属节点组|
|维护与倍率|PATCH /admin/nodes/{node}|maintenance 为真时状态置为 maintenance，解除后回到 offline 等待心跳|
|轮换凭证|POST /admin/nodes/{node}/credential|撤销该节点全部旧令牌|
|节点组成员|POST /admin/node-groups/{group}/members|action 为 add 或 remove，重复加入幂等，移除不存在的成员返回 404|
|路由策略|GET、POST /admin/routing/policies|scope 为 global、group、node、plan、subscription。global 不带 target_id，其余必须带。plan 的目标是套餐版本 ID|
|草稿版本|POST /admin/routing/policies/{policy}/versions|default_action 加规则列表，返回 version_id 与递增 revision|
|版本列表|GET /admin/routing/policies/{policy}/versions|含规范化规则和发布摘要|
|发布|POST /admin/routing/versions/{version}/publish|冻结版本并切换生效修订，返回摘要。已发布或低于当前生效修订的版本返回 409|
|回执|GET /admin/routing/versions/{version}/receipts|每个节点对该版本的最新回执|

规则字段为 priority、action、kind、value。value 规范化规则：

- domain、suffix：可填主机或 URL，只取主机，IDNA 转 ASCII、小写、去尾点。通配符、用户信息、端口和 IP 字面量返回 400。
- network：单地址扩展为 /32 或 /128，网段按掩码规范化，拒绝 IPv4 映射 IPv6 地址和带区域的地址。
- country：只接受 249 个正式分配的 alpha-2 代码，大写。EU、UK、XX 等返回 400。

同一版本内优先级不得重复，任一规则无效时整个草稿拒绝。回滚即用旧规则建新草稿再发布，修订号和摘要都会变化。

## 节点协议

节点请求头为 `Authorization: Node <token>`。用户与管理员令牌在节点接口返回 401，节点令牌也不能访问其他接口。每个节点每分钟 300 次，来源 IP 仍受全局限制。

|操作|路径|说明|
|---|---|---|
|心跳|POST /node/heartbeat|load_bps 0 至 10000，connections 非负。刷新在线状态并写样本。DTROS_NODE_OFFLINE_SECONDS（默认 120 秒）无心跳由 Worker 置为 offline|
|授权快照|GET /node/snapshot|node_id、users（另含 version_id、expires_at）与 routing，在同一 PostgreSQL 只读可重复读事务中读取。维护中 users 为空|
|用户列表|GET /node/users|当前应放行的订阅：subscription_id、credential、device_limit、rate_bps（字符串）。维护中返回空列表|
|路由快照|GET /node/routing|与本节点相关的生效策略，每条为 payload 字符串与 digest|
|回执|POST /node/routing/receipts|version_id、state、digest、error_code|
|流量|POST /node/traffic|最多 200 条累计计数，逐条返回结果|
|协议端点|POST /node/endpoints|host 与最多 4 个端点（protocol、port、server_name、REALITY 公钥与 short_id、flow、obfs_password），整体替换本节点端点。host 为空时取请求来源公网地址。SNI 必须为域名|

用户列表只包含账户正常、订阅 active 且在有效期内、持有有效订阅密钥、当期流量未用尽，并且套餐版本节点组包含本节点的订阅。credential 与订阅拉取 JSON 中的 credential 相同，订阅密钥轮换或撤销后改变。节点应定期全量拉取并替换本地用户表。超额、到期、暂停的订阅在下一次拉取时消失，断连期间节点继续使用旧列表，因此执行延迟取决于拉取周期。

路由快照的 payload 是规范 JSON，字段顺序固定，SHA-256 十六进制等于 digest。节点应先校验摘要，再原子替换本地规则，然后提交回执：

- applied：digest 必须等于发布摘要，否则 409。
- failed：必须带 error_code，最长 64 个可打印字符。
- removed：策略不再适用于本节点时提交。

面板对快照重算摘要，与发布记录不一致时拒绝下发并返回 500。回执只表示节点声明已应用规则。面板无法据此证明出口已拦截，实际拦截须在节点上实测。

流量上报每条包含 subscription_id、epoch、sequence、measured_at、upload_total、download_total，后两者为该世代内累计字节的十进制字符串。节点启动或计数器清零时生成新的 epoch UUID，序号从 0 开始。结果状态：

|状态|含义|
|---|---|
|settled|已结算|
|buffered|前面有缺口，补报后自动结算|
|duplicate|同一序号同一数值的重报|
|anomaly|计数回退，或无法找到所属周期，不计费|
|rejected|reason 为 invalid（字段或时间超出当前前 31 天至后 5 分钟）、not_served（本节点不服务该订阅）、conflict（同序号不同数值）|

增量计入 measured_at 所在的流量周期，计费字节为上下行增量之和乘节点倍率基点后向下取整。用户可用 GET /subscriptions/{subscription}/usage 查看小时汇总。

## 节点程序

cmd/node 只通过上表接口与面板交互，不持有面板密钥或数据库凭证。每 12 至 18 秒（随机）拉取 /node/snapshot、心跳和上报流量，快照最长使用 1 分钟，授权失败、过期或校验失败时关闭全部连接。所有协议共用同一套授权、路由策略、公网地址检查、目标端口白名单、按订阅限速和流量计数。

|协议|实现|凭证|
|---|---|---|
|VLESS+REALITY|sing-box，缺省 flow 为 xtls-rprx-vision。一键安装默认开启，作主力|nodes.VLESSUUID(credential)|
|Hysteria2|sing-box，可选 salamander 混淆。一键安装默认开启，作备用|credential|
|AnyTLS|sing-box，使用节点域名证书。一键安装默认开启（9443）|credential|
|Trojan|节点进程内 TLS 监听，支持 CONNECT 与 UDP（CMD 3 帧）。配置网站目录时认证失败或非 Trojan 连接回落到自有网站（明文 HTTP，ALPN http/1.1），否则直接断开。需显式设置 LISTEN（安装脚本 --trojan）|credential|

### 一键安装

在管理端添加节点或轮换凭证后，弹窗给出安装命令（需 DTROS_ORIGIN 为 HTTPS，API 配置 DTROS_NODE_DIST）。填写节点域名后附加 `--host`，REALITY 伪装站点可留空（使用节点自有网站）。先把域名解析到 VPS，放行 TCP 80、443、9443 与 UDP 443，再以 root 执行：

```sh
curl -fsSL 'https://面板/api/v1/node/install.sh' | sudo DTROS_NODE_TOKEN='node_…' bash -s -- --panel 'https://面板' --id '节点ID' --host 'hk1.example.com'
```

脚本要求 systemd 与 amd64 或 arm64，依次：下载节点程序与固定版本 sing-box（校验摘要），创建 dtros-node 系统用户，换发令牌（命令中的令牌随即失效），用 certbot 向 Let's Encrypt 申请节点域名证书（或安装 --cert/--key），部署自有网站，生成 REALITY 密钥，写入 /etc/dtros-node 下 0640 配置，安装并启动 dtros-node.service（仅授予 CAP_NET_BIND_SERVICE）。节点启动后向面板上报协议端点，用户重新拉取订阅即可使用。重复执行会保留令牌、REALITY 模式与密钥，可用于升级。

证书只用公共 CA 签发：节点用系统根证书校验自己的证书，自签名或名称不符时拒绝启动；导出的客户端配置正常校验证书，不含 skip-cert-verify 或指纹。浏览器打开 https://节点域名 看到真实证书与自有网站（REALITY 把未认证连接转发给回环上的网站）。

|选项|说明|
|---|---|
|--host|必填，解析到本机的节点域名，用作客户端地址、证书名与自有网站|
|--cert、--key|自备公共 CA 证书（含中间证书），缺省用 certbot 申请并自动续期|
|--email|certbot 注册邮箱，可不填|
|--site-dir、--site-port|自有网站内容目录（含 index.html）与回环端口（缺省 10443）|
|--sni|缺省 self（自有网站）；填外部网站域名或 auto 改为借用外部网站|
|--no-hy2、--hy2-obfs|关闭 Hysteria2，或开启 salamander 混淆|
|--no-anytls、--trojan|关闭 AnyTLS，或开启 Trojan|
|--vless-port、--hy2-port、--anytls-port、--trojan-port、--ports|端口与允许的目标端口|

节点自助换发：POST /node/credential 返回新令牌，旧令牌在确认前仍有效；用新令牌 POST /node/credential/confirm 撤销其余凭证。同时有效凭证最多 4 个。GET /node/install.sh 与 GET /node/dist/{arch} 无需认证，不含秘密。

环境变量均以 DTROS_NODE_ 开头：

|变量|缺省|说明|
|---|---|---|
|PANEL|无|面板源地址，必须 HTTPS，仅回环 IP 可用 HTTP|
|ID|无|节点 ID|
|TOKEN_FILE|/etc/dtros-node/token|节点令牌文件|
|HOST|空|客户端连接地址（域名），随端点上报；为空时面板取上报来源公网地址|
|（信号）|—|SIGHUP 让 sing-box 重新加载证书，供 systemctl reload 与 certbot deploy hook 使用|
|SITE_LISTEN、SITE_DIR|空|自有网站的回环监听地址（供 REALITY 回落）与静态文件目录（也供 Trojan 回落），为空不启用|
|LISTEN|空|Trojan 监听地址，为空时不开启 Trojan|
|CERT、KEY|/etc/dtros-node/fullchain.pem、privkey.pem|节点域名证书，Trojan、自有网站、Hysteria2 与 AnyTLS 共用，须能被系统根证书校验|
|PORTS|80,443|允许的目标端口，TCP 与 UDP 共用。一键安装缺省 53,80,443|
|MAX_CONNECTIONS|1024|并发连接上限，Trojan 与 sing-box 桥接共用|
|COUNTRY_FILE|空|运营者授权的 CIDR,国家代码 文件，有国家规则时必需|
|STATE_DIR|/var/lib/dtros-node|待上报流量批次与生成的 sing-box 配置|
|SINGBOX、PROTOCOLS_FILE|空|sing-box 可执行文件绝对路径与协议文件，两者同时设置才启用三种协议|

协议文件示例如下，未出现的协议不启用。private_key 由 `sing-box generate reality-keypair` 生成，公钥交给客户端。文件含私钥，权限应为 0600。

```json
{
  "vless_reality": {"port": 443, "server_name": "hk1.example.com", "handshake_server": "127.0.0.1", "handshake_port": 10443,
    "private_key": "<X25519 私钥>", "short_ids": ["0123abcd"]},
  "hysteria2": {"port": 8443, "up_mbps": 0, "down_mbps": 0, "obfs_password": ""},
  "anytls": {"port": 9443}
}
```

成员新增或凭证变化时节点先 `sing-box check` 再以 SIGHUP 重载，两次重载至少间隔 30 秒。重载会中断 sing-box 上的全部现有连接（已实测）。只有订阅移除时不重载：桥接立即拒绝被移除订阅的 TCP 与 UDP，已移除用户留在 sing-box 配置中，直到下一次新增触发的重载或最多 1 小时后清理。撤销与到期在桥接处立即生效，不等重载。UDP 经桥接的 SOCKS5 UDP ASSOCIATE 转发，每个数据报按目标执行端口白名单、公网地址检查与路由策略，只接收已发送目标的回包，计量与限速与 TCP 共用；Trojan UDP 在 TLS 流内按帧传输，同样逐包授权并按客户端来源地址计入设备。

限额：rate_bps 按订阅令牌桶限速，各协议共用。device_limit 为同一订阅在本节点同时活动的客户端来源 IP 数，各协议合计：Trojan 在准入时拒绝超额的新地址；sing-box 承载的协议由节点每秒读取 sing-box 本地 Clash API（127.0.0.1 随机端口与随机密钥）的连接表，保留最早出现的地址并关闭其余连接。同一 NAT 后的多台设备计为一台。

## 尚未完成

- 节点程序已有本机测试，尚未在真实出口验证拦截效果。GeoIP 由节点按运营者提供的 CIDR 文件匹配，数据源和授权待确定。
- 订阅导出已按节点上报端点生成 VLESS+REALITY、Hysteria2、AnyTLS 与 Trojan（Clash 与 sing-box），Surge 只输出 Trojan。certbot 申请与续期路径未在公网实测。
- 解绑时节点自行检测策略不再下发并提交 removed，面板不主动推送。
- 订阅拉取仍只有 json 和 text 两种格式，客户端专用格式待定。日、月汇总、归档和用量预警未实现。
