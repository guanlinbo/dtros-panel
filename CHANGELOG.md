# 变更日志

## 未发布

- 加密备份与附件联合恢复（决策 0019）：新增 /app/seal（filippo.io/age v1.4.0，只接受 age1pq1 后量子混合公钥）、scripts/backup-encrypted.sh 与 scripts/restore-encrypted.sh。数据库与附件一并加密备份，明文不落盘，按份数保留；恢复到新库与新卷，核对每条附件记录都有同名同大小的文件。
- 数据库连接隔离（决策 0018）：Compose 新增一次性服务 dbcerts（/app/dbcert，标准库签发私有 CA 与服务端证书），PostgreSQL 以 TLS 1.3 启动，pg_hba 拒绝明文 TCP 并要求 SCRAM；迁移器、API、Worker 与 roles 以 sslmode=verify-full 连接并带 application_name。新配置 DTROS_DATABASE_REQUIRE_TLS（Compose 为 true）使进程拒绝非 verify-full 连接串。
- 数据库角色连接上限（DTROS_DB_*_CONN_LIMIT，默认 5、20、20）由 roles 服务设置；新增 scripts/db-rotate.sh 轮换四个数据库口令与服务端证书。
- 修复：CI 下载固定版本 sing-box 1.14.10（校验 SHA-256）并设置 DTROS_SINGBOX，此前 nodeagent 端到端测试在 CI 跳过，覆盖率 71.65% 低于门槛；.gitignore 的 coverage* 误忽略 scripts/coverage.sh，改为只匹配仓库根目录。
- 修复：CI 的开发环境步骤与 scripts/preview.sh 未生成三个数据库角色口令，自决策 0014 起 Compose 会拒绝启动。
- PostgreSQL 审计日志：连接与认证、断开、DDL 与角色变更、锁等待，前缀含角色、库、进程名与来源。全部 Compose 服务日志按 10 MB × 5 轮转。
- 余额自动续费（Goose 020，决策 0015）：Worker 每分钟为开启自动续费、24 小时内到期的订阅从钱包续费，每个到期周期至多 3 次、至多成功 1 次；失败按余额不足、套餐不可续费和其他原因归类并发站内信。新增 GET /subscriptions/{id}/renewal。
- 管理端用户与资金工具（Goose 021，决策 0016）：代建用户（不设密码，由用户找回密码设定）、编辑资料（改邮箱撤销会话）、余额调整与人工补单。调账和补单需要新权限 finance.adjust，四个写操作都要求动态码并写审计，资金经不可变账本入账，幂等键重放返回首次结果。
- 兑换码与手动重置流量（Goose 022，决策 0017）：管理员按批次生成余额、时长或流量兑换码，明文只返回一次，库内存摘要；用户兑换每分钟限 5 次，并发兑换按剩余次数成功。套餐版本可设 reset_price，用户可在当期重置流量，费用从余额扣除。
- 修复：找回密码成功后为尚未验证的账户写入 verified_at。此前管理员代建的用户和被管理员改过邮箱的用户设好密码后仍是未验证状态，下单返回 403，节点也不下发。
- 新增浏览器验收 frontend/tests/tools.spec.ts（兑换码、调账、人工补单、代建用户）。
- make integration 超时由 4 分钟调到 6 分钟，本机耗时已到 194 秒。
- 补充集成测试：人工补单的未知订单 404、已取消订单 409，调账未知用户 404，支付中途换渠道 409。

- 节点协议端点与订阅导出：新增 node_endpoints（Goose 019）与 POST /node/endpoints。节点在快照同步后上报端点（REALITY 公钥由私钥推导），host 缺省取上报来源公网地址。Clash 与 sing-box 导出按 VLESS+REALITY、Hysteria2、AnyTLS、Trojan 顺序生成，Surge 仍只含 Trojan；未上报端点的节点沿用 trojan:// 端点。
- 证书只用公共 CA：节点按系统根证书校验自身证书，不通过即拒绝启动；移除 selfsigned 子命令；导出配置不含 skip-cert-verify、insecure 或指纹。一键安装要求 --host 域名，缺省用 certbot 申请 Let's Encrypt 证书并在续期后重启节点。
- REALITY 缺省回落到节点自有网站（DTROS_NODE_SITE_LISTEN、SITE_DIR）：浏览器打开 https://节点域名 看到真实证书与正常网页；外部伪装站点改为 --sni 可选。AnyTLS 默认开启，Trojan 改为 --trojan 开启。安装弹窗增加节点域名必填项。
- 节点执行 device_limit：同一订阅同时活动的来源 IP 数，各协议合计。Trojan 准入时拒绝，sing-box 协议经本地 Clash API 连接表事后关闭超额连接。rate_bps 限速沿用各协议共用的令牌桶。
- 节点处理 SIGHUP：证书续期后 deploy hook 执行 systemctl reload，sing-box 重载以读取新证书，节点自有网站与 Trojan 自动加载，不再重启节点进程。
- 新增 links 订阅格式：Base64 分享链接列表，不含 insecure 或证书指纹；订阅页增加“通用订阅”入口（复制地址）。管理端节点列表返回节点自报的协议端点，节点详情显示协议、地址、端口、SNI 与上报时间。
- 节点 UDP 转发：sing-box 的 UDP 按用户路由到桥接，桥接实现 SOCKS5 UDP ASSOCIATE，逐个数据报执行端口白名单、公网地址与路由策略，只收已发送目标的回包，双向计量限速，随授权撤销关闭。Trojan 支持 CMD 3 UDP 帧。Clash 导出为四种协议开启 udp。安装缺省目标端口加入 53。
- 订阅移除不再重载 sing-box：桥接立即拒绝被移除订阅，配置在下次新增或 1 小时后清理，避免一次撤销中断全部用户连接。
- 面板单机一键安装 scripts/install-panel.sh 与生产覆盖 compose.prod.yaml：Docker 官方源安装、.env 随机密钥（不覆盖已有值）、Caddy 自动证书与 HTTP 跳转、真实 SMTP、交互创建首个管理员（TOTP 二维码，凭据不落盘）。Caddy 路由拆为 deployments/routes.caddy，开发与生产共用；Compose 的 caddy 镜像可用 DTROS_WEB_IMAGE 覆盖。
- 订阅导入信息新增 formats（各客户端格式可导出项数）。节点未开启 Trojan 时 Surge 为 0，用户导入页把 Surge 标为不可用并说明原因，不再让下载返回 503；客户端卡片改为四列或两列，避免孤行。
- 数据库角色拆分（决策 0014）：database/roles.sql 建立 dtros_owner、dtros_migrate、dtros_app、dtros_api、dtros_worker，运行角色无 DDL、TRUNCATE、触发器管理与临时表权限，迁移记录只读；Compose 新增 roles、grants 一次性服务并要求三个角色口令；restore.sh 改为不恢复属主与授权并重新执行角色脚本；集成测试业务夹具以 dtros_api 运行。
- 外部支付截止分钟数与单笔充值上限改为可配置：DTROS_PAY_WINDOW_MINUTES（默认 30，5 至 1440）与 DTROS_MAX_DEPOSIT（默认 1000000000，1 至 1000000000000）。
- 补充流量分区兜底迁移的集成测试。
- 节点令牌有效天数与心跳超时改为可配置：DTROS_NODE_TOKEN_DAYS（默认 365，1 至 3650）与 DTROS_NODE_OFFLINE_SECONDS（默认 120，45 至 3600），Compose 与 .env.example 同步。
- Trojan 回落：认证失败或非 Trojan 连接交给自有网站，不再直接断开；安装脚本始终部署自有网站，Trojan 监听 ALPN 为 http/1.1。
- VLESS UUID 推导移至 internal/protocol，供面板导出与节点共用。

- 节点一键安装：添加节点或轮换凭证时返回 install_command，脚本自动选择 REALITY 伪装站点、下载节点程序与校验过摘要的 sing-box、换发令牌并安装 systemd 服务。新增 POST /node/credential、/node/credential/confirm、GET /node/install.sh、/node/dist/{arch}，配置项 DTROS_NODE_DIST，API 镜像内置 linux amd64 与 arm64 节点程序。
- 节点默认只开 VLESS+REALITY 与 Hysteria2；AnyTLS 与 Trojan 需真实域名证书。DTROS_NODE_LISTEN 缺省改为空（不开启 Trojan）。节点与面板的同步间隔加入随机抖动。
- 新增独立节点程序 cmd/node 与 GET /node/snapshot（同一只读事务给出订阅、套餐版本、到期时间与路由）。节点在本地校验快照摘要、执行路由策略、公网地址与端口限制、按订阅限速，并落盘重放流量批次。
- 节点在进程内提供 Trojan，并以独立 sing-box（1.12 及以上，GPL-3.0，不随仓库分发）提供 VLESS+REALITY、Hysteria2 与 AnyTLS。sing-box 按 auth_user 把连接交回节点的回环 SOCKS5 桥接，所有协议共用授权与计数。新协议的订阅导出和 UDP 转发尚未实现。
- 增加订阅导入页与首次使用引导、套餐筛选和跨页比较。更新后台运营概览，增加只读订阅详情、节点详情、当前页工单统计与快捷回复。沿用现有 API，本轮页面待验收。

## 0.11.0 独立前端与订阅导入 · 2026-12-20

- 新增官网、认证、用户中心、支付、管理工作区和路由策略编辑器。Caddy 根路径提供官网，独立工具保留 /panel/。
- 支持浏览器分角色刷新、站点内容发布、订单计价与退款工单查询、订阅节点和客户端导入、消息全部已读、管理员列表及设备命名。OpenAPI 与 SDK 现有 148 个业务操作。
- Goose 017 添加订阅设备别名，018 添加退款工单关联，一并更新只读恢复检查。原订阅拉取与非浏览器调用兼容。
- 保留未配置的外部服务状态。真实渠道、客户端及出口联调参见[前端待办](docs/frontend-todo.md)。

## 0.10.0 本地安全与性能验证、路由管理页 · 2026-12-20

- web/ 提供响应式中文路由管理页，离线演示、同源管理员登录、规则试算、草稿发布、历史和回执。开发 Caddy 在 /panel/ 提供页面，根地址跳转。
- 大策略按顺序索引域名、后缀、国家和网络，国家校验复用正式代码表。新增交叉验证、基准、短时负载和逐包覆盖率检查。
- API 和 Worker 默认关闭 pprof。启用时仅监听回环地址，拒绝跨源、命令行参数、超时长和并行采样。
- 增加只读恢复检查脚本。数据库仍为 Goose 16，API 契约和 TypeScript SDK 保持 0.9.0。

## 0.9.0 统计报表、监控与追踪 · 2026-12-20

- 新增 Goose 016：账本、用户、订单、流量汇总和工单的时间范围索引，queue_backlog() 与 known_zone() 函数，reports.read 权限。
- 开放 8 个操作：平台快照、账本口径财务日报、运营趋势、推广报表，财务、订单、佣金三种 CSV 导出（键集分页、公式前缀、导出审计），管理端用户详情。OpenAPI 与 SDK 升至 0.9.0。
- /metrics 新增队列、通知、支付卡单、对账、流量停滞、提现、节点与工单指标。新增 Prometheus 告警规则、promtool 规则单元测试、`make alerts` 和 Compose monitoring profile。
- HTTP 追踪接续 W3C traceparent，span 以路由命名并记录方法、状态码与请求 ID，失败日志附带 trace_id。

## 0.8.0 工单、公告与通知 · 2026-12-20

- 新增 Goose 015：工单更新与关闭时间、文本约束和队列索引，附件文件名、摘要、大小与类型约束，公告置顶，通知模板主题，通知渠道、发送时间与下次投递时间，support.manage、content.manage 权限。
- 开放 24 个操作：用户工单、追问与关闭，客服队列、回复、内部备注、分派与关闭，附件上传下载，公告草稿、发布、撤回与公开列表，站内信与已读，通知模板，投递记录。OpenAPI 与 SDK 升至 0.8.0。
- Worker 每 10 秒投递邮件通知，失败按 1、2、4、8 分钟退避，第 5 次失败标记 failed。新增配置 DTROS_ATTACHMENT_DIR，Compose 为 API 挂载附件卷。
- 附件按内容识别类型，下载强制附件方式、nosniff 与沙箱 CSP。全局请求体上限仅对附件上传放宽到 5 MiB。

## 0.7.0 优惠券与邀请返佣 · 2026-12-20

- 新增 Goose 014：优惠券停用与券码约束、提现收款信息密文与审核字段、每人一笔待处理提现的唯一索引、按订单状态同步优惠券占用的触发器，affiliate.manage 权限。
- 开放 16 个操作：优惠券管理，邀请码生成与基点调整，推广概况、佣金记录、佣金转入钱包，提现开关、提现申请、列表、详情与审核。POST /orders 新增可选 coupon，下单与充值结果新增 discount。OpenAPI 与 SDK 升至 0.7.0。
- 佣金按首单与续费基点计算，冻结期后由 Worker 结算，退款时冲正。佣金能否提现由管理端开关控制，缺省关闭，可随时转入钱包消费。
- 账本写入抽出为 internal/ledger。新增配置 DTROS_COMMISSION_FIRST_BPS、DTROS_COMMISSION_RENEW_BPS、DTROS_COMMISSION_HOLD_HOURS。参见 [优惠券与推广](docs/promotion.md) 和 [决策 0007](docs/decisions/0007-affiliate.md)。

## 0.6.0 节点、访问路由与流量 · 2026-12-20

- 新增 Goose 013：流量报告结算时间与异常标记、待结算与凭证等索引、按月预建流量分区的 ensure_traffic_partitions 函数，nodes.manage 与 routing.manage 权限。
- 开放 17 个操作：节点登记、列表、维护与倍率、凭证轮换、节点组成员，路由策略、草稿、版本、发布、回执，用户小时用量，以及节点心跳、用户列表、路由快照、回执和流量上报。OpenAPI 与 SDK 升至 0.6.0，新增 Node 安全方案。
- 路由规则规范化：IDNA 主机、网段掩码、249 个 ISO 3166-1 alpha-2 代码。发布冻结版本并记录规范载荷 SHA-256，节点回执须与摘要一致，回滚即发布新版本。
- 流量按节点、订阅、世代、序号去重，缺口暂存待补报，计数回退标记异常，按节点倍率向下取整计入 measured_at 所在周期。Worker 每分钟标记心跳超时节点离线并预建分区。
- 不兼容：订阅拉取 json 格式的 data 由数组改为对象 {credential, nodes}。参见 [节点接入](docs/nodes.md) 和 [决策 0006](docs/decisions/0006-nodes.md)。

## 0.5.0 钱包与支付 · 2026-12-20

- 新增 Goose 012：订单库存预留标记、支付中到期索引、内置余额渠道、渠道类型约束、对账与账本索引，billing.manage 权限。
- 复式账本服务：钱包入账、消费、退款冲正，只锁被扣减的用户科目并校验余额不为负。
- 开放 17 个操作：钱包与流水、充值、订单列表与详情、余额支付、Mock 渠道支付与签名回调、取消、渠道管理、退款到钱包、对账差异。OpenAPI 与 SDK 升至 0.5.0。
- 外部到账先入钱包再在保存点内履约，迟到、取消后或履约冲突的到账保留在钱包。库存改为开始支付时预留，超时、取消和失败时释放。
- 新增可选配置 DTROS_PAYMENT_SECRETS。参见 [支付接入](docs/billing.md) 和 [决策 0005](docs/decisions/0005-billing.md)。

## 0.4.0 套餐与订阅 · 2026-12-20

- 新增 Goose 011：套餐版本名称、层级与发布事务标记，已售版本节点组封存，试用领取表，到期与周期索引，plans.manage 权限。
- 开放 16 个接口：套餐发布、上下架、版本历史、节点组、公开目录、试用、订阅列表和详情、暂停恢复撤销、密钥轮换、设备、历史、付费意图和订阅拉取。OpenAPI 与 SDK 升至 0.4.0。
- 订阅按 UTC 月末截断并保留原始锚定日。到期瞬间左闭右开。Worker 每分钟过期待支付订单、落库到期订阅并补建流量周期。
- 提供 Phase 5 履约入口 subscription.ApplyPaid。当前不收款，不模拟已付款。未知资源和越权访问统一返回 404。参见 [接入说明](docs/subscriptions.md)。

## 0.3.0 身份与权限 · 2026-12-20

- 新增 Goose 010、用户认证与资料管理、注册审核、邀请码、密码找回、登录设备和历史、重复刷新检测。
- 加入管理员初始化、独立认证、强制 TOTP、角色授权、批量操作与审计。支持用户 TOTP、恢复码、Passkey 和 Google OIDC。
- 更新 OpenAPI 与 SDK，新增 Mailpit、加密邮件任务及双维限流。升级必须设置独立的 DTROS_AUTH_KEYS。参见 [接入指南](docs/identity.md)。

## 0.2.0 开发基线 · 2026-12-20

- Phase 0 确立独立 Go 模块化单体，记录依赖来源、领域边界、数据字典和设计决策。
- Phase 1 引入 Chi、Koanf、slog、pgxpool、Valkey 探测、OpenTelemetry、Prometheus、OpenAPI、TypeScript 客户端及开发编排。
- Phase 2 增加 Goose 与 River 迁移、过期验证码清理、sqlc 查询、并发和数据库往返测试。引入访问路由版本、规则冻结、节点回执与内存判定。
