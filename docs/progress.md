# 开发进度

更新于 2026-12-21。当前已实现 Phase 0–10 的本地开发基线，Goose 版本 22。新工作区见[前端进度](frontend-progress.md)与[功能待办](frontend-todo.md)。下一会话先读 [AGENTS.md](../AGENTS.md) 和 [待办](TODO.md)，继续 Phase 11 余下的生产准入：监控通知、镜像发布与回退、公网 VPS 验证。节点程序与出口拦截实测、真实收款与打款、Telegram 与 Webhook 通知仍待完成。

当前优先开发页面。独立导入页、定价与后台概览改版、订阅和节点详情、客服统计及快捷回复已写入，后续统一联调。

## 阶段验收

- **Phase 0** 完成官方版本调研、开源项目行为对照、架构、ER 和数据字典。初始空仓库没有可编译目标。完成实现后对照迁移、字典与 ER，三者的 59 个业务实体名称集合一致。[技术选型](decisions/0001-stack.md) 和 [一致性决策](decisions/0002-consistency.md) 记录依据。
- **Phase 1** API、配置、缓存连接、日志、指标与可选追踪编译成功。首轮 go test -cover ./... 通过。独立 Worker 与数据库集成在 Phase 2 联合验收。API 只暴露健康和指标。
- **Phase 2** PostgreSQL 19 两种独立实例均跑通迁移和约束测试。Testcontainers 从空库升级到 9，重复 up 不产生步骤，回滚到 0 后确认无残留业务表，再升级。实测持久卷从 8 升到 9。路由内核可从数据库加载已发布规则。尚无管理端、节点下发或实际流量拦截。

## Phase 11 加密备份与附件联合恢复（2026-12-21）

依据[决策 0019](decisions/0019-encrypted-backup.md)。新增依赖 filippo.io/age v1.4.0 与 filippo.io/hpke v0.4.0（均 BSD-3-Clause，age 要求 Go 1.25+）。新增 internal/platform/seal、cmd/seal、scripts/backup-encrypted.sh、scripts/restore-encrypted.sh。没有新迁移。

在 dtros-drill22 上演练（镜像重新构建，私钥只放在会话临时目录模拟离线保存）：

- 首次加密备份 2.6 秒，产出 db.dump.age（约 1.0 MB）、attachments.tar.age 与 manifest，目录与文件权限 0700/0600；密文头为 mlkem768x25519 接收者；在备份目录中检索最新用户邮箱，命中 0。
- 首次恢复即发现真实问题：演练库是从 dtros-web-check 的数据库备份载入的，附件卷没有随之迁移，7 条附件记录只有 1 个文件。联合核对报 records=7 files=1 missing=6 并失败，保留新库与新卷。这说明此前只做数据库的恢复演练无法发现附件缺失。从 dtros-web-check 附件卷（只读挂载）补齐 6 个文件后重新备份恢复，用时 5.5 秒通过，verify-restore 31/19/24/3/6/7 与源库一致，恢复卷文件 SHA-256 与源卷逐一相同，卷根目录属主 65532、权限 700。
- 编写时两次失败：解压时归档的 ./ 条目先把目标目录改为 65532 的 0700，root 无 DAC_OVERRIDE 无法继续写入；随后 chown 之后再 chmod 缺 FOWNER。改为先 chmod、再 chown 空卷，再以 65532、无任何能力解压。
- 拒绝路径：篡改密文而 manifest 不变，校验和不符，未建库；篡改密文并改写 manifest，age 报分块认证失败，pg_restore 单事务回滚，新库 0 张表；非接收者私钥解密失败，新库 0 张表；传统 X25519 公钥被拒，未产生输出目录；目标卷已存在时拒绝；DTROS_BACKUP_KEEP=1 时只保留最新一份。
- 兼容性：以 go install 构建官方 age v1.4.0 CLI，解密附件包可列出文件，解密数据库得到 PGDMP 头。

门禁：make check 通过；make lint 首轮 1 条 SA1019（测试中故意生成传统 X25519 密钥以验证被拒），加带理由的 nolint 后 0 issues；make vuln 无漏洞（含新依赖）；make race 通过（22 个包）；make integration 通过，211 秒；make coverage 通过，合计 86.56%。

单元测试：seal 92.3%（多接收者往返 3 MiB、非接收者、截断、篡改、公钥推导、拒绝传统密钥与非 age 输入），cmd/seal 91.1%。未做大体量备份的耗时与内存测量，备份定时任务与异地同步未在真实服务器安装。

## Phase 11 数据库连接隔离（2026-12-21）

依据[决策 0018](decisions/0018-database-isolation.md)。新增 cmd/dbcert 与 internal/platform/dbtls（只用标准库）、deployments/postgres/pg_hba.conf、scripts/db-rotate.sh，database.Open 在 DTROS_DATABASE_REQUIRE_TLS 为真时拒绝非 verify-full 连接串，Compose 全部服务加日志轮转。没有新迁移，roles.sql 不变。

在隔离项目 dtros-drill22（版本 22，已有数据）上原地升级，先备份。环境是 WSL2 上的隔离 dockerd，镜像 dtros-panel:drill22 重新构建。实测结果：

- 升级：dbcerts 新签 CA 与服务端证书，postgres 因启动参数变化重建，roles、migrate（schema version 22）、grants 正常退出，全部服务健康。pg_stat_ssl 显示 dtros-api、dtros-worker 全部连接为 TLSv1.3，明文业务连接为 0。三个登录角色的 rolconnlimit 为 5、20、20。
- 拒绝路径（从同一 Compose 网络的 psql 容器）：sslmode=disable 被 pg_hba 拒绝（no encryption）；以容器名而非 postgres 连接时主机名不匹配被拒；不用私有 CA 时证书校验失败；强制 TLS 1.2 握手失败；错误口令认证失败；用 sslmode=require 启动迁移器时进程报 “database connection must use sslmode=verify-full” 退出。
- 连接上限：同时打开 6 个 dtros_migrate 会话，第 6 个返回 too many connections for role。
- 审计日志：postgres 日志含 connection authorized（角色、库、application_name、TLS 版本与套件）、pg_hba 拒绝、认证失败、角色脚本的 DDL；全部容器日志中检索四个数据库口令与 DTROS_AUTH_KEYS，命中 0。容器日志驱动为 json-file，10m × 5。
- 口令轮换：db-rotate.sh password api 用时 9.4 秒，期间每 0.5 秒探测一次 /health/ready，60 次中 2 次失败（约 1 秒不可用）。随后轮换 worker、migrate、postgres，四个旧口令全部认证失败，新口令可用，.env 保持 0600。轮换 postgres 后下次 compose up 重建了数据库容器，Worker 断连约 6 秒后自动重连，已写入文档。
- 证书轮换：db-rotate.sh cert 前后以 Go 探针读取服务端证书指纹，reload 后即返回新指纹，postgres 未重启。
- 业务回归：经 Caddy 重跑端到端脚本全部通过，包括代建用户、调账重放、兑换码、人工补单与真实 Worker 自动续费（钱包 4800），USD 账本合计 0。
- 备份恢复：backup.sh、restore.sh、verify-restore.sh 在新配置下通过，恢复库 31/19/24/3/6/7 与源库一致，79 张表归 dtros_owner。

单元测试：dbtls 覆盖 85.2%（签发、幂等、强制重签、主机名变化、临近到期、私钥缺失、CA 损坏、外来证书，以及回环 TCP 上的 TLS 1.3 握手与主机名校验），cmd/dbcert 85.7%，database.VerifiesServer 覆盖六种 sslmode 与多主机回退。首版握手测试用 net.Pipe，主机名不匹配时双方互相阻塞而超时，已改为回环 TCP。

门禁（同机 WSL2，Go 1.27.5）：make check 通过；make race 通过（20 个包）；make lint 0 issues（首轮 1 条 staticcheck S1024 已改）；make vuln 无漏洞；make integration 通过，219 秒；make coverage 通过，各业务包均不低于 85%，合计 86.56%（dbtls 属 platform，不计入门槛）。未改路由判定与页面，未跑 make bench、make load、node --test web/tests 与 Playwright。一键安装脚本本身未改，但没有在新配置下重跑容器演练；CI 文件已补角色口令，远端 Actions 仍未运行。

## 自动续费、管理工具与兑换码（迁移 020–022）

上一会话写完迁移、查询、服务、HTTP、OpenAPI、SDK、页面和集成测试后中断，没有记录验收。本会话补跑验证，补齐数据字典、ER 与文档。共 69 张业务表，165 个业务操作和 3 个基础设施接口。脚本核对迁移与字典、ER 的表名集合一致，HTTP 路由与 OpenAPI 的方法和路径集合一致。依据见[决策 0015](decisions/0015-auto-renew.md)、[0016](decisions/0016-admin-tools.md)、[0017](decisions/0017-redeem-codes.md)。

### 2026-12-21 验收

- WSL Linux amd64、Go 1.27.5。sqlc diff 无差异。make check、make race 通过，make lint 0 issues，make vuln 报告 No vulnerabilities found。
- make integration 使用隔离 Docker 引擎上的 PostgreSQL 19 Testcontainers，带 -race 通过，耗时 182.1 秒，含 TestAutoRenew、TestAdminTools、TestRedeemAndReset，TestSchema 执行 22 步迁移、回滚到 0 再升级。
- 首次 make coverage 未过：billing 84.38%。补充集成断言：调账未知用户 404、人工补单未知订单 404、用户已取消的订单补单 409 且无收款和审计、支付中途换用另一已启用渠道 409 且原支付不变。之后 make coverage 通过（DTROS_SINGBOX 指向 sing-box 1.14.10），15 包均不低于 85%，合计 4470/5163（86.58%），billing 420/493（85.19%），redeem 87.88%。
- make load 通过：订阅拉取与流量上报各 56 次、并发 8，p95 分别为 225 ms 和 179 ms，仅为本机短时数据。make bench 通过，1000 条规则未命中约 572–579 ns/op，后缀约 459–475 ns/op，零分配。node --test web/tests/*.test.js 7/7 通过。
- 前端在 node:24-alpine（--network none）中 tsc、eslint、prettier 通过，npm test 20/20。SDK 重新生成与仓库内容一致，npm run check 通过。
- 未接入外部支付，自动续费只走余额。

### 2026-12-21 Compose 升级、端到端与恢复演练

- 用 pg_dump 备份原开发项目 dtros-web-check 的版本 18 库（17 个用户、10 个订阅、3 个生效策略、6 条规则、6 个附件记录，无账本交易），原项目未改动。以 docker build --network host 构建 dtros-panel:drill22 与 dtros-web:drill22，新建隔离项目 dtros-drill22（独立 env，三个角色口令新随机生成，PANEL_PORT 58971，58961 因 WSL 回环占用无法绑定），把备份载入空库后执行 compose up：roles、migrate（18 升到 22）、grants 退出 0，API、Worker、Caddy 健康。升级后聚合数与原库一致，全部表归 dtros_owner，dtros_api 对新表可写、不可 TRUNCATE，manual 渠道停用，finance.adjust 与 redeem.manage 已注册，续费通知模板 2 个。
- 经 Caddy 访问 /、/app/wallet、/admin/marketing、/panel/、/health/ready、/api/v1/site 为 200，/metrics、/debug/pprof/ 为 404。
- 端到端脚本（Python，经 Caddy 与 Mailpit）：/app/admin 建临时 owner 管理员，动态码按时间步不重用；代建用户、重复 409、用户经找回密码设口令后登录、用户令牌访问管理端 401；调账与同键重放返回同一记录、同键异额 409；发布带 reset_price 的按日套餐并余额购买；未用流量时重置 409；时长兑换码（小写加空格输入）兑换后到期延长 3 天，重复 409 code_exhausted，未知码 404；充值单人工补单及重放；第二个按日订阅开启自动续费后，真实 Worker 在一分钟内完成续费，到期延后 1 天，另一订阅不在窗口内无记录；钱包 4800 与 5000−300×3+700 一致。数据库 USD 分录合计 0，续费通知 2 条，三服务日志无错误、口令、TOTP 密钥或兑换码明文。
- **发现并修复缺陷**：第一次运行在代建用户下单时返回 403。找回密码只写口令，未写 verified_at，代建用户和被管理员改邮箱的用户因此无法下单、节点不下发。新增 MarkVerified 查询，找回成功时在同一事务写入。TestAdminTools 先加“代建用户找回密码后可充值”的断言并确认失败，修复后通过；重建镜像后端到端全部通过。
- 版本 22 恢复演练：scripts/backup.sh 备份（重复写同一文件被拒），restore.sh 恢复到 dtros_restored22，verify-restore.sh 通过，用户 20、订阅 14、账本 11、生效策略 3、规则 6、附件记录 6，与源库一致；六张新表行数与分录合计一致，属主均为 dtros_owner。未演练附件卷。
- 修复后 make check、make race 通过，make lint 0 issues，make vuln 无漏洞，make integration 194.1 秒通过，make coverage 通过（auth 85.89%，合计 86.56%）。integration 超时由 4m 调为 6m。
- 浏览器：新增 frontend/tests/tools.spec.ts，在 dtros-drill22 经 Caddy 通过，覆盖兑换码生成与 CSV、钱包兑换、用户详情改资料与调账、人工补单、代建用户；admin.spec、member.spec 同环境通过，详见[前端进度](frontend-progress.md)。编写过程中两次失败均为测试问题（资料接口不返回用户 ID；同一时间步动态码重用被拒），已修正测试。
- 演练项目 dtros-drill22 保留运行，内含临时管理员与测试用户，不是生产数据。

## 节点程序与多协议（Phase 6 后续）

- 2026-12-20 新增 cmd/node 与 GET /node/snapshot。Trojan 在节点进程内实现，VLESS+REALITY、Hysteria2、AnyTLS 由独立 sing-box 进程终结，经回环 SOCKS5 桥接交回节点统一授权、执行路由策略、限速和计数。依据见 [决策 0012](decisions/0012-node.md)。没有新的 Go 依赖或数据库迁移。
- WSL Linux amd64、Go 1.27.5 下 make check、make race、make lint（0 issues）、make vuln（No vulnerabilities found）通过。make integration 使用隔离 Docker 29.10.2 引擎和 PostgreSQL 19 Testcontainers，以 -race 通过，耗时 144.925 秒，新增断言覆盖快照字段、组外节点、维护状态和非节点令牌 401。
- 节点包单测与回环端到端测试覆盖 Trojan 转发与计数、错误凭证、未列端口、策略拒绝、桥接认证、撤销即断、快照摘要篡改、缺国家数据、跨节点策略、公网地址判定、限速、待上报批次失败保留与原样重放。设置 DTROS_SINGBOX 后，用官方 sing-box v1.14.10 linux-amd64（摘要与 GitHub 发布记录一致）同时作服务端和客户端，以 -race 重复 5 次通过：三种协议转发、流量归属、SIGHUP 新增成员（进程未重启）、撤销后三种协议都被拒绝。
- 一键安装：make check、make race、make lint（0 issues）、make vuln 通过，sqlc 无差异。make integration（-race，150.372 秒）新增覆盖：安装命令格式、脚本与程序下载、非法架构 404、自助换发后旧令牌 401、管理员轮换与确认竞争（被撤销令牌不能换发或撤销新令牌）、8 路并发换发只成功 3 次且有效凭证不超过 4 个、确认后只剩 1 个、管理员令牌 401。安装脚本通过 shellcheck 0.11.0 与 bash -n。前端 tsc、eslint、prettier 通过，Node 24 容器内 npm test 18/18。
- 在隔离 Docker 引擎的 Debian 13 + systemd 特权容器（宿主网络，桥接网络因 IPv4 转发关闭不可用）中，对 HTTPS 假面板实际执行面板给出的命令：自动选定伪装站点 www.python.org，下载并校验 sing-box 1.14.10，安装令牌只使用一次即换发并确认，服务以 dtros-node 用户运行，配置均为 root:dtros-node 0640，仅 sing-box 监听 443/TCP 与 443/UDP，桥接仅在回环地址。真实 sing-box 客户端经 REALITY 与 Hysteria2 访问 https://1.1.1.1 均返回 200，假面板收到递增的累计流量；无密钥的普通 TLS 连接 443 得到伪装站点的有效证书与 200。重复执行保留令牌、伪装站点与 REALITY 密钥，服务继续可用。本机 DNS 为假 IP（198.18.0.0/15），节点按设计拒绝这类地址，因此域名目标未在此环境验证。测试后容器已删除。
- 用 buildx 构建 API 镜像，/app/dist 含 node-linux-amd64 与 node-linux-arm64，运行用户仍为 65532，构建后删除临时镜像。docker compose config 在占位变量下解析通过，DTROS_NODE_DIST 进入共享后端环境。
- 未验证：真实出口与公网客户端、REALITY 对外部握手目标的实际表现、UDP、长时间负载、ARM64 节点运行。
- 端点、导出、证书与限额（2026-12-20，同一环境）：make check、make race、make lint（0 issues）、make vuln（No vulnerabilities found）通过，sqlc diff 无差异。make integration（-race，PostgreSQL 19 Testcontainers）145.390 秒通过，TestSchema 迁移 19 步、回滚到 0 再升级；TestNodes 覆盖端点上报、非法上报整体 400（空列表、私网 host、重复协议、错误公钥、非 hysteria2 带混淆、IP 作 SNI、未知指纹字段）、导出顺序 REALITY→HY2→AnyTLS、host 缺省取来源地址、配置不含 skip-cert-verify/insecure/指纹、Surge 无可导出项 503、重报整体替换。
- 节点包（DTROS_SINGBOX 指向 sing-box 1.14.10，-race，count=3 通过）：TestExportedProfileConnects 用面板 subscription.Export 实际生成的 sing-box 配置经 sing-box check 后驱动真实客户端，四种协议均转发成功；客户端不信任测试根证书时 Hysteria2、AnyTLS、Trojan 全部失败，证明不跳过校验；系统根证书下自签名证书被 buildEndpoints 拒绝；浏览器式 HTTPS 访问 REALITY 端口得到自有网站页面（HTTP/2）；设备限额 1 时第二来源地址 127.0.0.2 的 VLESS、Hysteria2、AnyTLS 连接在 5 秒内被关闭，首个连接不受影响，首个设备断开后第二设备可用。TestTrojanDeviceLimit 覆盖准入拒绝与释放；TestSiteHandler 覆盖目录、越界路径、符号链接与方法。
- Debian 13 + systemd 容器（宿主网络）实跑新安装脚本：测试根证书装入系统信任库，--host node.test --cert/--key，服务 active；curl 不加 -k 访问 https://node.test/ 得到 HTTP/2 200 自有网站，证书 CN=node.test；其他 SNI 握手失败；端点上报 host node.test、三协议、无指纹字段；Clash API 仅监听 127.0.0.1；按导出格式手写、仅依赖系统信任库的 sing-box 客户端经 REALITY、Hysteria2、AnyTLS 访问 https://1.1.1.1 均 301；配置文件 root:dtros-node 0640。容器已删除，宿主端口已释放。
- 证书重载、管理端端点与 links 格式（2026-12-20，同一环境）：make check、make race、make lint（0 issues）、make vuln 通过；make integration（-race）159.716 秒通过，TestNodes 新增管理端节点列表 protocols 与 links 格式（Base64，三条链接，无 insecure）断言；节点包在真实 sing-box 1.14.10 下 -race count=2 通过，新增证书替换后发重载信号、AnyTLS 出示新证书的断言（去掉信号也通过，说明 sing-box 1.14.10 自身监视证书文件，信号为兜底）；TestShareLinks 解析四种链接核对参数、IPv6 方括号与名称转义；前端 tsc、eslint、prettier 通过，npm test 18/18（node:24-alpine，无网络）。links 未在 v2rayN、Shadowrocket、Hiddify 真机导入验证。
- UDP 转发（2026-12-20，同一环境）：make check、make race、make lint（0 issues）通过，make integration（-race）139.069 秒通过。TestBridgeUDP 覆盖错误桥接密码、未知订阅、回显、未列端口丢弃、双向计量、撤销即关闭关联；真实 sing-box 1.14.10 下 TestSingBoxProtocols 与 TestExportedProfileConnects（导出配置）经 REALITY、Hysteria2、AnyTLS 完成 UDP 回显，未列端口被丢弃，-race count=3 通过。Debian 13 + systemd 容器重装新版本后，仅依赖系统信任库的 sing-box 客户端经三种协议 TCP 访问 https://1.1.1.1 均 301，经 SOCKS5 UDP 向 1.1.1.1:53 查询 example.com 均得到 45 字节、1 条答案的应答（与直连一致）；容器已删除。未验证 QUIC 网页、游戏等长时 UDP 场景和真实公网丢包表现。
- 移除不重载与覆盖率（2026-12-20，同一环境）：只有订阅移除时 sing-box 不重载，TestSingBoxProtocols 断言撤销后配置文件不变、另一订阅的保持连接继续回显；把清理间隔改为 0 的变异测试使该断言失败（配置被重写、连接中断），证实 sing-box 重载会中断全部连接。新增 Run 端到端（仅 Trojan、真实 sing-box + 自有网站回落 + 面板拒收后重报）、非法启动配置、证书重载、证书名称与 IP 证书、SOCKS 认证与 UDP 头异常、域名 UDP 目标与解析缓存测试；修正 UDP 测试每次新建套接字导致“未列端口丢弃”断言失效的问题（中继按首个来源地址锁定）。make coverage（DTROS_SINGBOX=sing-box 1.14.10）通过：nodeagent 85.04%，合计 86.56%，各包均不低于 85%；未设置 DTROS_SINGBOX 时 nodeagent 为 58.26%，门槛失败。make load：feed 77.2 req/s（p95 218.86ms），traffic 78.4 req/s（p95 141.161ms），仅测试进程内本机服务。node --test web/tests/*.test.js 7/7 通过（Node 20.20.2）。make bench 未运行：本阶段未改路由判定。
- Trojan 回落与 UDP（2026-12-21，同一环境）：Trojan 监听在不消费数据的前提下识别已知订阅摘要，其余连接交给进程内自有网站；Trojan CMD 3 在 TLS 流内按帧转发 UDP，与 SOCKS5 关联共用逐包授权、计量和设备计数。单测：TestTrojanFallback（浏览器 200、错误摘要得到 HTTP 400 而非断开、有效请求照常转发）、TestFallbackLifecycleAndTrojanKey、TestTrojanUDP（未列端口丢弃、回包端口正确、关联带客户端地址）；导出配置端到端增加 Trojan UDP（真实 sing-box 1.14.10 客户端）。Debian 13 systemd 容器以 --trojan 安装：浏览器访问 https://node.test:8443/ 得到自有网站 HTTP/1.1 200，443 仍为 HTTP/2 200；sing-box Trojan 客户端（仅系统信任）TCP 得到 301，经 UDP 向 1.1.1.1:53 查询得到 45 字节应答（1 条记录）。容器已删除。make check、make race 通过，make lint 0 issues，make vuln No vulnerabilities found，make coverage（DTROS_SINGBOX）通过：nodeagent 85.13%，subscription 87.26%，合计 86.55%。
- 节点令牌有效期与心跳超时可配置（2026-12-21）：sqlc 重新生成，sqlc diff 无差异；配置单测覆盖默认值与越界；make integration 通过（139.744s），新增断言：签发令牌有效期 365 天，心跳超时 600 秒时 5 分钟未心跳仍在线、默认 120 秒时离线。docker compose config -q 通过（占位 DTROS_AUTH_KEYS 与 POSTGRES_PASSWORD），API、Worker、迁移器均带两项变量；未重建镜像启动 Compose。
- 分区兜底迁移测试（2026-12-21）：TestSchema/payments_and_traffic 新增断言，5 个月后的用量先落入 traffic_usage_default，ensure_traffic_partitions(6) 把它迁入对应月份分区并清空默认分区，再次执行创建 0 个分区；go test -tags integration -run TestSchema 通过（PostgreSQL 19 Testcontainers）。
- 支付截止与充值上限可配置（2026-12-21）：sqlc diff 无差异；make integration 通过（146.040s），新增断言：发起外部支付后截止约 30 分钟、充值 1000000001 返回 400、MaxDeposit=100 时 101 被拒。
- 覆盖率复核（2026-12-21）：中途一次 make coverage 因 nodeagent 84.65% 未过门槛（时序相关路径波动），补充快照节点不符、open 拒绝路径、Trojan UDP 畸形帧测试后 make coverage 通过：nodeagent 85.82%，合计 86.79%，make lint 0 issues。另发现 WSL 回环会接受已关闭端口的连接，测试改用已取消上下文制造拨号失败。make race 通过，make vuln No vulnerabilities found。
- 数据库角色拆分（2026-12-21，WSL Ubuntu，PostgreSQL 19 Testcontainers 与隔离 Compose 项目）：TestRuntimeRoles 验证 dtros_api、dtros_worker 建表、建临时表、改表、删表、TRUNCATE、禁用触发器、SET session_replication_role、建函数、建角色、删迁移记录均被拒（42501），非属主 GRANT 未生效，SchemaReady 通过，分区预建可用且新分区归 dtros_owner，迁移会话 current_user 为 dtros_owner 且非超级用户；TestRolesUpgrade 验证超级用户建立的旧库执行脚本后对象全部转给 dtros_owner，迁移角色可回滚并重做第 19 步，重建的表对运行角色开放。业务夹具改为 dtros_api 后 make integration 通过（148.535s）。隔离 Compose 项目 dtros-roles-test（新卷、单独镜像标签）：roles、migrate、grants 退出 0，API 健康，会话只有 dtros_api 与 dtros_worker，对象全部归 dtros_owner，Goose 19，分区 4 个，River 任务执行，PostgreSQL 日志无口令语句，API 与 Worker 日志无权限错误；backup.sh、restore.sh（新逻辑）、verify-restore.sh 演练通过，恢复库对象归 dtros_owner 且运行角色权限正确。测试项目与镜像已删除，未改动正在运行的 dtros-web-check 项目。shellcheck 0.11.0 无告警。
- 导入页格式可用性（2026-12-21）：逻辑复核发现缺省安装不开 Trojan 时 Surge 订阅必然 503，而导入页仍提供 Surge。GET /subscriptions/{id}/imports 新增 formats，TestNodes 断言旧 Trojan 地址时四种格式均为 1，上报 REALITY、HY2、AnyTLS 后 clash、sing-box、links 为 3、surge 为 0；make integration 通过（153.342s）。OpenAPI 与 SDK 重新生成，npm run check 通过；前端 tsc、eslint、prettier 通过，npm test 18/18（node:24-alpine，--network none）。未在浏览器中实际查看新样式。
- 面板一键安装（2026-12-21）：shellcheck 0.11.0 无告警；caddy validate 通过开发、生产（internal 与 ACME 邮箱两种）配置；镜像构建时发现 Dockerfile.frontend.dockerignore 未放行新增的 Caddy 文件，已修正并确认镜像内三份配置齐全。Debian 13 systemd 容器连接宿主 Docker，使用仓库副本、独立项目名 dtros-install-test、预构建镜像（--skip-build）与 --tls-internal 安装：roles、migrate、grants 退出 0，API、Caddy 健康；https://panel.test/ 返回 HTTP/2 200，/health/ready 正常，http 308 跳转 https，/metrics 404，证书 SAN 为 panel.test；API 的 Origin、RP ID、SMTP 为生产值，数据库会话只有 dtros_api 与 dtros_worker，.env 为 600。伪终端驱动按脚本显示的密钥计算 TOTP 完成管理员创建，下一周期动态码经 HTTPS 登录 200 并可读取 /admin/users，错误密码 401。重复执行退出 0，跳过管理员创建，密钥不变，服务保持健康。另在无 Docker 的 Debian 13 容器（systemctl 替身）中验证从 Docker 官方 apt 源安装 Docker 29.10.2 与 Compose v5.8.1，并生成 600 权限 .env，随后因无守护进程按预期停止。未验证：真实域名的 Let's Encrypt 签发、真实 SMTP 投递、compose build 在目标机联网构建（本机守护进程构建默认无网络，测试使用预构建镜像）、Ubuntu 与 arm64。测试容器、卷、镜像与副本已删除，未改动 dtros-web-check 项目与 dtros-panel_* 数据卷。
- 未验证：certbot 向 Let's Encrypt 申请与续期（容器无公网域名，未向真实 CA 发请求）、mihomo 客户端实际加载导出 YAML（下载 mihomo 被权限拦截，字段依据官方文档）、NAT 后多设备与移动网络换 IP 下的设备限额体验。

## Phase 11 已开始本地恢复演练

- 2026-12-20 独立开发 Compose 项目执行 scripts/backup.sh、scripts/restore.sh、scripts/verify-restore.sh。从版本 16 备份恢复至新建库，在只读事务下校验结构和一致性。核对 1 个用户、2 个生效策略、2 条规则，比较原库和恢复库的生效版本、摘要、动作和域名，汇总结果相同。临时管理员仅用于隔离库。该样本无账本交易、订阅和附件，未演练附件卷、真实密钥或非空财务数据恢复。未部署生产环境。

## Phase 10 路由管理页、安全复核与性能

2026-12-20，沿用 Phase 9 数据库和 API。详细数据见 [复核报告](phase10.md)、[设计决策](decisions/0010-hardening.md) 和 [管理网页](../web/README.md)。

- WSL Ubuntu 24.04、Go 1.27.5。go mod verify、go mod tidy -diff、make check、make race 通过。make lint 首次提示三个测试文件的 goimports 格式问题，修复后 0 issues。make vuln 报告 No vulnerabilities found。make integration 带 -race 使用 PostgreSQL 19 Testcontainers 通过，耗时 161.702 秒。
- make coverage 使用独立 PostgreSQL 19，11 包均达到 85%，合计 2524 / 2912 个语句。make bench 通过，1000 条混合规则未命中由 14303 降到 595.5 ns/op，首条后缀拒绝由 393.6 增到 479.1 ns/op。make load 对同一订阅并发拉取和上报通过，另跑 TestLocalLoad -race 通过。未验证生产容量或真实节点拦截。
- 管理页在 Windows Chrome 无界面模式下验证 1440×960 和 390×844 视图、离线演示编辑、保存、发布。首次快速打开弹窗出现一次表单未就绪，修复延迟 close 事件后以 120 ms 点击间隔复测。Node 24 下 7 项测试通过。WSL Node 18 首次缺少全局 crypto，测试改用 node:crypto 注入后，两版各 7 项通过。
- 开发 Compose 使用 docker build --network=host 构建，隔离项目端口 58951，迁移器版本 16。Caddy 的 /panel/ 与静态资源 200，未登录的路由列表 401，/metrics 与 /debug/pprof/ 为 404。Mailpit 注册、登录、刷新与登出通过。真实浏览器经 Caddy 使用临时管理员完成登录、新建全局策略、添加后缀拒绝规则、保存、发布、退出，并检查数据库生效修订。未运行远端 Actions。

## Phase 9 统计报表、监控与追踪

共 62 张业务表（本阶段无新表）、135 个 /api/v1 操作和 3 个基础设施接口。HTTP 路由与 OpenAPI 方法和路径集合一致（135 对 135），operationId 无重复。参阅 [报表与监控](reports.md)、[设计决策](decisions/0009-reports.md)。

### 2026-12-20 验收

- WSL Linux amd64、Go 1.27.5 执行 make check、make race、make lint、make vuln 全部通过。lint 首轮 1 项 goimports 已修正，最终 0 issues。govulncheck 报告 No vulnerabilities found。
- make integration 指向本会话临时启动的独立 PostgreSQL 19.0（仅监听 127.0.0.1），带 -race 通过，主套件 62.8 秒。TestSchema 先升级到 16，回滚到 0，再重新升级。
- TestReports 用真实下单、券、余额支付、退款、佣金结算和提现打款生成账本，并以 payment 凭证模拟到账，覆盖以下场景：
  - 财务：上海时区下 USD 收入 1900、退款 1000、净收入 900、付费订单 2、到账 10000、佣金 180、打款 100，EUR 单独成行。按币种复核净收入等于收入科目余额、佣金等于支出科目余额的相反数。币种过滤生效。
  - 参数：非法时区、带引号的时区、非法日期、倒置区间、超过 366 天和小写币种均返回 400。
  - 快照：用户、有效订阅、钱包与佣金余额正确，各币种分录平衡。
  - 趋势：同一时刻在 UTC 与上海时区落在不同日期，空日期补 0。推广报表的邀请、券折扣和佣金状态合计正确。
  - CSV：带 BOM 和表头，limit 2 分页，游标续读至结束；以 = 开头的套餐名加单引号前缀；状态与币种过滤生效；非法 limit、状态和币种返回 400；审计条数等于成功导出次数。
  - 其他：用户详情的资料、订阅、余额和订单正确，未知用户返回 404。/metrics 含业务指标且 dtros_business_up 为 1。用户令牌访问报表与用户详情返回 401，日志不含邮箱。
- TestTraceExport 用本地 OTLP HTTP 接收端解码导出的 protobuf，验证 service.name、上游 trace ID 与父 span 接续、路由命名、属性，以及未匹配路由开启新链路。未与真实采集器联调。
- 变异检查：去掉 CSV 公式前缀后 TestReports 失败，恢复后通过。
- report 包单元测试覆盖公式前缀、导出行数上限、时区名格式、币种汇总与平衡判断。internal/report 在 TestReports 下语句覆盖率 85.4%。
- promtool 3.17.0（官方发行包，sha256sums.txt 校验通过）：check rules 发现 10 条规则，test rules 通过，check config 通过。首轮测试发现两处错误并已修正：节点告警表达式缺少 on() 导致永不触发，以及积压告警的预期时间算错。
- 开发 Compose：
  - 用 docker build --network host 重建镜像。默认与 monitoring profile 的 compose config 均校验通过。迁移器把开发库从 15 升到 16，服务全部健康。
  - 端到端脚本经 Caddy 读取：快照中 USD 分录平衡；上海时区 30 天财务报表的 USD 净收入 2100 等于数据库收入科目余额；趋势 30 天；订单 CSV 带 BOM，limit 3 时返回 3 行和下一页游标；用户详情可读；Caddy 对 /metrics 返回 404。
  - Prometheus v3.17.0 抓取 dtros-api 目标为 up，dtros_business_up 为 1，加载两组规则（3 条与 7 条），无触发中的告警。
  - 测后检查：数据库版本 16，导出审计 1 条。API 与 Worker 日志 7 行，无邮箱、错误或 panic，Prometheus 日志无错误。
  - 测试后执行 `--profile monitoring down`，保留数据卷。开发库新增一个测试管理员和一条导出审计。
- npm run generate 与 npm run check 通过，Node 20.20.2。
- 未配置 Alertmanager，未与真实 OTLP 采集器联调，数据库与 Worker 尚无 span。

## Phase 8 工单、公告与通知

共 62 张业务表（本阶段无新表）、127 个 /api/v1 操作和 3 个基础设施接口。HTTP 路由与 OpenAPI 方法和路径集合一致（127 对 127），operationId 无重复。参阅 [工单、公告与通知](support.md)、[设计决策](decisions/0008-support.md)。

### 2026-12-20 验收

- WSL Linux amd64、Go 1.27.5 执行 make check、make race、make lint、make vuln 全部通过。lint 首轮 3 项 errcheck 已修正，最终 0 issues。govulncheck 报告 No vulnerabilities found。
- make integration 指向本会话临时启动的独立 PostgreSQL 19.0（仅监听 127.0.0.1，测试后已停止并删除数据目录），带 -race 通过，主套件 64.2 秒。TestSchema 先升级到 15，回滚到 0，再重新升级。
- TestSupport 覆盖以下场景：
  - 模板：telegram 渠道、email 缺主题、模板语法错误均返回 400，同键覆盖。
  - 工单校验：非法优先级、空白主题、多行主题返回 400。他人工单返回 404，用户提交内部备注返回 400。
  - 客服消息：内部备注不改变状态，用户看不到内部备注和客服 ID。公开回复把工单置为 waiting。
  - 通知：站内信按模板渲染，重复事件不重复写入。邮件投递一次且内容正确，已发送的不重复投递。他人标记已读返回 404，本人标记后未读数为 0。
  - 投递失败：SMTP 连续失败 5 次后标记 failed，错误码为 send_failed，共写入 6 条尝试记录。
  - 分派：无权限的分派对象返回 400，可按分派人筛选。
  - 附件上传：PNG 通过，文件名清理生效。可执行文件和 HTML 返回 400，超过 5 MiB 返回 413。第 4 个附件返回 409。他人上传返回 404，给客服消息上传返回 404，超过 30 分钟返回 409。
  - 附件下载：响应头正确。用户读他人附件和内部备注附件返回 404，管理端可读，用户令牌访问管理端下载返回 401。
  - 工单状态：用户追问后重新打开，关闭后重复关闭、追问、客服回复和客服关闭均返回 409。每人第 11 个未关闭工单返回 409。
  - 公告：草稿不可见，过去的到期时间返回 400，重复发布返回 409，置顶优先，撤回后重复撤回返回 409。
  - 其他：共 12 条审计，日志不含邮箱和工单正文。
- 变异检查：放开内部备注附件的用户访问限制后，TestSupport 失败；恢复后通过。
- 单元测试覆盖内容识别（含 WebP、SVG 和非 UTF-8 拒绝）、文件名清理、文本校验、模板渲染与缺失字段、存储键校验。support、notify、storage 三个包在 TestSupport 下语句覆盖率合计 82.3%。
- 开发 Compose：
  - 用 docker build --network host 重建镜像。docker compose config 校验通过。迁移器把开发库从 14 升到 15，服务全部健康。附件卷目录属主为 65532、权限 700。
  - 端到端脚本经 Caddy 完成以下流程：保存站内信与邮件模板，新建、发布并公开读取置顶公告；Mailpit 注册用户后提交工单、上传 PNG 附件；客服回复后站内信标题正确，Worker 投递的邮件出现在 Mailpit，通知状态为 sent；下载附件，内容与 nosniff、attachment 响应头一致。
  - 测后检查：数据库版本 15。deliver_notifications 完成 14 次，sweep_subscriptions 完成 17 次。日志 15 行，无邮箱、正文、错误或 panic。
  - 测试后执行 compose down，保留数据卷。开发库新增测试管理员、模板、公告、用户和工单，附件卷新增一个文件。
- npm run generate 与 npm run check 通过，Node 20.20.2。
- 未接入 Telegram、Webhook，未做附件病毒扫描和孤立文件清理，用户语言偏好未建模。

## Phase 7 优惠券与邀请返佣

共 62 张业务表（本阶段无新表）、103 个 /api/v1 操作和 3 个基础设施接口。HTTP 路由与 OpenAPI 方法和路径集合一致（103 对 103），operationId 无重复。参阅 [优惠券与推广](promotion.md)、[设计决策](decisions/0007-affiliate.md)。开发中根据产品要求改为"佣金能否提现由管理端开关控制，缺省关闭"。

### 2026-12-20 验收

- WSL Linux amd64、Go 1.27.5 执行 make check、make race、make lint、make vuln 全部通过，lint 0 issues（首轮 2 项 staticcheck 已修正），govulncheck 报告 No vulnerabilities found。
- make integration 指向本会话临时启动的独立 PostgreSQL 19.0（仅 127.0.0.1，测试后停止并删除数据目录），带 -race 通过，主套件 60.0 秒。TestSchema 升级到 14、回滚到 0 后再升级。
- TestPromotion 覆盖：券码格式、超额基点、倒置时间 400，重复券码 409，停用与重复停用 404；限定套餐、币种不符、门槛、未开始、已停用、不存在和格式错误的券统一 409；券码大小写与空白规范化，百分比折扣，幂等重放返回同单，同键换券或去券 409；完成后占用转为 used，每人次数用尽 409，new_only 对老用户 409、新用户可用；固定金额封顶后应付 1，取消释放次数后可再用，第三次超出每人限制；总量 3 的券 6 人并发只成功 3 单；邀请注册绑定、首单 20% 与续费 5% 计佣、Worker 结算、冻结中退款冲正、已结算退款从佣金扣回、调整基点后按新基点计佣；转入钱包幂等、换金额 409、超额 409；提现缺省关闭 403，开启后申请、重放、换收款信息 409、第二笔待处理 409、超额 409，用户与列表不含收款信息而详情可解密，审核状态机非法转换 409、打款与驳回记账正确，关闭开关后旧申请仍可驳回、新申请 403、旧键重放返回原单；已结算佣金不足扣回时退款 409 且订单保持 completed；账本合计为 0，16 条审计，日志不含收款信息，用户令牌访问管理端和管理员令牌访问用户端均 401。
- 变异检查：去掉优惠券总量限制后 TestPromotion 失败，恢复后通过。
- 单元测试覆盖券码规范化、折扣取整与封顶、佣金取整与溢出、配置边界。promotion 与 ledger 在 TestPromotion、TestBilling 下语句覆盖率 81.6%。TestBilling、TestCommerce 在账本抽取后保持通过。
- 开发 Compose：docker build --network host 重建镜像，迁移器把开发库从 13 升到 14，服务健康。本次以临时生成的 Mock 密钥和 DTROS_COMMISSION_HOLD_HOURS=0 启动（未写入 dev.env）。端到端脚本经 Caddy 完成：管理员建渠道、发布套餐、建券，Mailpit 注册邀请人和被邀请人并绑定邀请码，被邀请人经 openssl 签名回调充值 5000，用小写券码下单得折扣 100、应付 900，余额支付后邀请人冻结佣金 90，Worker 在下一轮结算为可用佣金 90；转入钱包 10，提现关闭时申请 403，开启后申请 20、管理端详情解密收款信息、批准并标记打款，关闭开关后佣金余额 60、钱包 10。数据库版本 14，全账本合计 0，sweep_subscriptions 完成 14 次，日志 25 行无收款信息、错误或 panic。测试后 compose down，保留数据卷。开发库新增测试管理员、渠道、套餐、优惠券和用户。
- npm run generate 与 npm run check 通过，Node 20.20.2。
- 未接入真实打款渠道，paid 只记录线下打款。已结算佣金不足扣回时需人工处理，尚无调账工具。

## Phase 6 节点、访问路由与流量

共 62 张业务表（本阶段无新表）、87 个 /api/v1 操作和 3 个基础设施接口。脚本比对 HTTP 路由与 OpenAPI 的方法和路径集合一致（87 对 87），operationId 无重复。参阅 [节点接入](nodes.md)、[设计决策](decisions/0006-nodes.md)。

### 2026-12-20 验收

- WSL Linux amd64、Go 1.27.5 执行 make check、make race、make lint、make vuln 全部通过，lint 0 issues，govulncheck 报告 No vulnerabilities found。
- make integration 指向本会话临时启动的独立 PostgreSQL 19.0（仅 127.0.0.1，测试后停止并删除数据目录），带 -race 通过，主套件 46.8 秒。TestSchema 升级到 13、回滚到 0 后再升级。
- TestNodes 覆盖：非法地区 400、重名 409、令牌只存摘要、伪造令牌和管理员 Bearer 访问节点接口 401、心跳置在线、成员重复加入幂等与移除不存在 404、无密钥订阅不下发、节点用户凭证与订阅拉取一致、组外节点和维护节点不下发、密钥轮换改变代理凭证；通配符、无效国家、IPv4 映射地址和重复优先级 400，草稿不下发，发布后重复发布 409，已发布规则修改被触发器拒绝，快照载荷哈希等于发布摘要且规则已规范化，错误摘要回执 409、失败回执缺错误码 400、未知状态 400，节点范围策略不外泄，回滚修订 3 摘要变化，低于生效修订的旧草稿不能发布；流量首条结算、缺口暂存、补报后连续结算、重复与冲突、计数回退异常且基线不变、未来和过旧时间拒绝、新世代从 0 起算、非服务节点拒绝、倍率 1.5 向下取整、明细与小时汇总合计等于周期已用量、他人查看用量 404、8 路并发乱序上报只计费一次、超额后从用户列表消失；心跳超时离线、分区预建、凭证轮换后旧令牌 401。
- 变异检查：去掉缺口判断后 TestNodes 失败，恢复后通过。
- 单元测试覆盖 249 个国家代码、主机与网段规范化及拒绝情形、载荷稳定性、计费取整与溢出饱和。internal/nodes 在 TestNodes 下语句覆盖率 81.4%。
- 开发 Compose：docker build --network host 重建镜像，迁移器把开发库从 12 升到 13 并退出 0，服务全部健康，宿主端口仍以 PANEL_PORT=58941 临时覆盖。端到端脚本经 Caddy 完成：管理员初始化与登录、登记节点、建节点组并加入成员、发布试用套餐、建组范围策略、提交含 URL 和国家规则的草稿并发布、节点心跳、伪造令牌 401、节点拉取快照并校验 SHA-256、提交 applied 回执并在管理端读回、Mailpit 取码注册、领取试用、生成密钥、拉取订阅、节点用户列表凭证一致、乱序流量上报与补报、重复上报、用户小时用量 600 字节（300 字节乘 2 倍），数据库周期已用量一致。Worker 补建 traffic_usage_202702（202612 与 202701 由迁移 006 创建），sweep_subscriptions 完成 9 次，日志 24 行无节点令牌、错误或 panic。测试后 compose down，保留数据卷。开发库新增一个测试管理员、节点、节点组、套餐和策略。
- npm run generate 与 npm run check 通过，Node 20.20.2。
- 没有节点程序，未在真实出口验证任何拦截效果，GeoIP 未接入。路由回执仅代表节点声明。ensure_traffic_partitions 中兜底分区已有目标月份数据时的迁移分支尚未测试。

## Phase 5 钱包与支付

共 62 张业务表、70 个 /api/v1 操作和 3 个基础设施接口。脚本比对迁移、字典与 ER 的表名集合一致，HTTP 路由与 OpenAPI 的方法和路径集合一致（73 对 73）。参阅 [支付接入](billing.md)、[设计决策](decisions/0005-billing.md)。

### 2026-12-20 验收

- WSL Linux amd64、Go 1.27.5 执行 make check、make race、make lint、make vuln 全部通过，lint 0 issues，govulncheck 报告 No vulnerabilities found。
- make integration 指向本会话临时启动的独立 PostgreSQL 19.0（仅 127.0.0.1，测试后停止并删除数据目录），带 -race 通过，主套件 44.6 秒和 44.1 秒。
- TestBilling 覆盖：渠道密钥引用校验与默认停用、内置渠道不可改、充值幂等与载荷冲突、停用渠道拒绝支付、重复发起返回同一支付、错误签名与超时时间戳 401、非 Mock 渠道与未知流水 404、同一事件 8 路并发只入账一次、同键不同报文 409、余额支付 8 路并发只成功一次、余额不足整体回滚且不占库存、外部支付预留最后库存后他人无法下单、超时过期释放库存、取消后和过期后到账入钱包、失败回调释放库存且之后成功入钱包、履约冲突回滚保存点而资金留钱包、金额不符写对账差异、差异处理和重复处理、退款冲正并撤销订阅、重复退款与充值退款 409、普通用户令牌访问管理端 401，以及全账本合计为零、收入等于未退款完成订单。
- 变异检查：放宽余额非负校验后 TestBilling 在余额不足用例失败，恢复后通过。
- 单元测试覆盖手续费向下取整与溢出、密钥配置解析、签名与 5 分钟窗口边界、大小写和篡改报文、事件字段校验。
- 去重后覆盖率：billing 283/348（81.3%），subscription 353/446（79.1%），plan 60/79（75.9%），httpapi 373/423（88.2%）。
- 开发 Compose：用 docker build --network host 重建镜像（引擎为 --bridge=none，compose build 无法联网）。迁移器把开发库从 10 升到 12 并退出 0，API、Worker、Caddy、PostgreSQL、Valkey、Mailpit 正常运行。宿主 58931 端口被 WSL 外的进程占用，本次以 PANEL_PORT=58941 临时覆盖，未修改 dev.env。端到端脚本经 Caddy 完成：管理员初始化与登录、建渠道并启用、发布并上架套餐、Mailpit 取码注册、充值、按文档 openssl 命令签名回调两次（均 200，只入账一次）、余额购买、订阅详情、密钥轮换和订阅拉取。数据库为版本 12，USD 分录合计为 0，sweep_subscriptions 已完成 4 次，容器日志无签名、密钥、外部流水号或错误。测试后执行 compose down，保留数据卷。
- 开发库因此新增 owner 角色和两个测试管理员（第一次运行在登录前因端口失败中断）。npm run generate 与 npm run check 通过，Node 20.20.2。
- 未接入真实支付渠道，原路退款、提现、手续费入账和部分退款未实现。Mock 渠道只用于开发测试。

## Phase 4 套餐与订阅

共 62 张业务表、54 个 /api/v1 操作和 3 个基础设施接口。用脚本比对迁移、字典与 ER 的表名集合一致，HTTP 路由与 OpenAPI 的方法和路径集合一致。参阅 [接入说明](subscriptions.md)、[设计决策](decisions/0004-subscriptions.md)。

### 2026-12-20 验收

- 前一会话写入 011 迁移、sqlc 查询和服务代码，但因额度中断，未接入 HTTP 和 Worker，也未格式化。本会话补齐格式与导入分组、CommerceAPI 路由、Worker 订阅清理任务、未找到映射为 404、OpenAPI 与 SDK、单元和集成测试以及文档。
- 在 WSL Linux amd64 使用 Go 1.27.5 执行 make check、make race、make lint、make vuln。构建、测试、vet、gofmt 通过，lint 为 0 issues，govulncheck 报告 No vulnerabilities found。
- make integration 使用 DTROS_TEST_DATABASE_URL 指向本会话在临时目录启动的独立 PostgreSQL 19.0 实例（仅 TCP 127.0.0.1，信任认证，测试后停止并删除数据目录），带 -race 两次全部通过，主套件分别为 41.2 秒和 37.6 秒。未使用 Testcontainers，未触碰本机已有的 PostgreSQL 16。
- 新增 TestCommerce 覆盖：参数与动态码校验、乐观锁版本冲突、旧版本节点组追加被触发器拒绝（23514）、公开目录隐藏旧版本与下架套餐、8 路并发试用只生成一条订阅、库存售罄、跨账户 404、密钥轮换后旧密钥失效、设备上限和撤销、暂停恢复、访问历史计数、到期瞬间拒绝访问与 Worker 落库、幂等键重放与载荷冲突、未付款和少付款拒绝履约、8 路并发履约只写一条 fulfillments、下架后续费保持原版本、流量包、换档方向与设备、换档后流量周期唯一、过期意图清理。
- 单元测试覆盖月末截断与原始日锚定、闰年、跨年、非 UTC 输入、按日和试用期限、到期瞬间左闭右开、周期窗口与停机补建、流量余额溢出、状态迁移表。
- 用 -coverpkg 合并单元与集成覆盖并按语句块去重：plan 60/79（75.9%），subscription 339/425（79.8%），httpapi 302/333（90.7%），合计 83.8%。覆盖率只反映这三个包。
- npm run generate 和 npm run check 通过，本机 Node 20.20.2，低于开发文档建议的 Node 24。
- 支付履约测试由夹具直接写入成功支付，只验证履约入口，系统不存在真实或模拟收款。开发 Compose 的容器内验证见 Phase 5 记录。客户端专用订阅格式、节点协议凭证和出口拦截未实现。

## Phase 3 身份与权限

共 61 张业务表、38 个 /api/v1 操作和 3 个基础设施接口。已逐项核对迁移、字典与 ER 的表名以及 HTTP 路由与 OpenAPI 的方法和路径。启动必须提供 DTROS_AUTH_KEYS。没有默认管理员。参阅 [操作指南](identity.md)、[设计决策](decisions/0003-identity.md)、[开发指南](development.md)。

### 2026-12-20 验收

- 在 WSL Linux amd64 执行 go mod verify、go mod tidy -diff、make check、make race、make lint、make vuln。构建、格式、测试、vet 全部通过。lint 为 0 issues，govulncheck 未发现可达的已知漏洞。四个命令均完成 Linux ARM64 交叉编译，未做 ARM64 真机验证。
- make integration 使用 PostgreSQL 19 Testcontainers 和 -race 通过，最终主套件耗时 83.002 秒。后加请求策略测试在独立 PostgreSQL 19 库以 -race 单独通过。再次运行 vet 和 lint 通过。覆盖全量迁移和回退、竞争注册和刷新、二次验证重放、恢复码消费、审批和邀请、角色权限即时撤销、批量操作回滚、审计、封禁和账户安全操作。
- 开发 Compose 镜像重新构建，数据库由版本 9 升至 10。Caddy、API、PostgreSQL、Valkey、Mailpit、Worker 实际启动。本机接口测试经 River 和 Mailpit 收信，取码注册、登录、查询资料、刷新和退出均为 HTTP 200。无外部邮件发送。测试后关闭临时引擎和本机数据库。
- 合并单元与集成覆盖文件，用 go tool cover 汇总四个包得到 88.1%。auth 为 561/650（86.3%），httpapi 为 234/255（91.8%），keys 为 33/37（89.2%），google 为 17/17（100%）。覆盖率只反映这四个包，不能视为生产可用证明。复现命令如下。

```sh
go test -tags=integration -count=1 -coverpkg=./internal/auth,./internal/platform/httpapi,./internal/platform/keys,./internal/platform/google -coverprofile=coverage.out ./internal/auth ./internal/platform/httpapi ./internal/platform/keys ./internal/platform/google ./tests
go tool cover -func=coverage.out
```

- npm run generate 和 npm run check 通过。Google 用本地测试签发者、PKCE 参数与 nonce 验证协议，另测身份绑定和登录。Passkey 用本地测试认证器完成注册、签名和登录。外部 Google 项目、实体认证器、外部 SMTP、前端与远端 Actions 尚未联调。没有创建实际管理员，未接入真实支付或节点执行。

## Phase 0–2 历史检查记录

WSL Ubuntu 24.04，Linux amd64，Go 1.27.5，PostgreSQL 19.0，Docker 29.10.2，Compose 5.8.1。Windows 原环境缺少 Go 和 Docker，验证使用独立工具和临时 Docker 引擎，未安装系统服务。Go Windows 版位于被忽略的 .local/go/bin。测试后已关闭临时服务。WSL 工具与卷缓存位于 ~/.cache/dtros-5DfyJj。验证时 Docker BuildKit 使用宿主网络下载模块，服务运行在 Compose 网络。默认安装按 [部署说明](deployment.md) 运行。

|检查|观察结果|
|---|---|
|go mod verify、go mod tidy -diff、sqlc generate|模块校验通过，生成 pgx v5 查询|
|make check|三个命令构建、go test、go vet -tags=integration、gofmt 检查通过|
|make race、make integration|通过。最终 Testcontainers 竞态测试包 11.529 秒，仅是本机测试耗时|
|go test -cover -count=1|config 88.2%，httpapi 100%，routing 90.6%。三个包单测，不代表系统覆盖率|
|make lint、make vuln|golangci-lint 报告 0 issues，govulncheck 报告 No vulnerabilities found|
|约束与 Worker|成功支付、回调事件和流量重报各 8 路竞争只写入 1 条。跨用户续费、账本空凭证、不平、修改、删除、清空、迟到分录均被拒。Worker 删除过期样本、保留有效记录|
|路由|域名、子域边界、IDNA、单 IP、IPv6、国家、未知归属、默认拒绝、版本冻结及真实数据库加载通过|
|开发容器|镜像构建、迁移退出 0、API 用户 65532、Caddy 就绪 200、公开指标 404、内网指标可读、Valkey PONG、River 清理任务完成|
|备份和恢复|两个脚本运行成功。恢复至独立新库，核对 68 张 public 物理表、版本 9 和分录校验函数|
|TypeScript|npm run generate 与 npm run check 成功。本机 npm 9.2 触发 Redocly 依赖的版本提示，建议使用开发文档所列版本|
|ARM64|三个入口 CGO_ENABLED=0 交叉构建为 Linux aarch64 ELF，未做真机运行|

## Phase 0–2 当时的验证范围

以上只验证当前基础设施和数据库约束。未验证生产容量、实际支付渠道、用户认证、GeoIP 库质量、节点拦截、远端 GitHub Actions 或 OTLP 采集器。正式生产部署、负载基准与商业功能按 [路线图](../ROADMAP.md) 执行。
