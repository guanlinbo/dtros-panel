# 开发指南

使用 Go 1.27.5、sqlc 1.31.1、golangci-lint 2.16.0、govulncheck 1.11.0、支持 CGO 的编译器与 Docker。SDK 建议 Node 24 和 npm 10 或更新。固定安装命令见 CI。根目录运行命令，配置按 configs/development.yaml、DTROS_CONFIG 指定的替代文件、DTROS_* 覆盖值加载。宿主进程不会自动读取 Compose 的 .env。

|环境变量|用途|
|---|---|
|DTROS_DATABASE_URL|必填，专用 PostgreSQL 19 连接串。Compose 中迁移器、API、Worker 分别以 dtros_migrate、dtros_api、dtros_worker 登录（决策 0014）|
|DTROS_DB_MIGRATE_PASSWORD、DTROS_DB_API_PASSWORD、DTROS_DB_WORKER_PASSWORD|Compose 必填，各至少 16 位且互不相同。由 roles 服务经 scripts/db-roles.sh 写入数据库，不经命令行参数。轮换用 scripts/db-rotate.sh（决策 0018）|
|DTROS_DATABASE_REQUIRE_TLS|默认 false，Compose 为 true。为真时连接串必须是 sslmode=verify-full（含 sslrootcert），require、verify-ca、prefer 都拒绝启动（决策 0018）|
|DTROS_DB_MIGRATE_CONN_LIMIT、DTROS_DB_API_CONN_LIMIT、DTROS_DB_WORKER_CONN_LIMIT|Compose 可选，默认 5、20、20，1 至 500。由 roles 服务写为各角色的 CONNECTION LIMIT|
|DTROS_BACKUP_RECIPIENTS / DTROS_BACKUP_KEEP|scripts/backup-encrypted.sh 使用。前者为 age1pq1… 后量子公钥列表（只放公钥），后者为保留份数，默认 14（决策 0019）|
|DTROS_IMAGE|可选，默认 dtros-panel:dev。Compose 后端服务使用的镜像标签|
|DTROS_AUTH_KEYS|API、Worker 和管理员命令必填，独立 64 位十六进制密钥，轮换见[安全说明](security.md)|
|DTROS_REVIEW / DTROS_REQUIRE_INVITE|默认均为 false，可分别开启注册审核和邀请码要求|
|DTROS_SMTP_HOST / DTROS_SMTP_PORT / DTROS_SMTP_FROM|Worker 发件配置。开发默认端口 1025。Compose 使用 Mailpit。宿主需显式设置主机|
|DTROS_SMTP_USER / DTROS_SMTP_PASSWORD / DTROS_SMTP_PLAIN|默认要求 STARTTLS。只有本地无认证收件器可显式启用明文 SMTP|
|DTROS_RP_ID / DTROS_ORIGIN|Passkey 的依赖方 ID 和客户端 Origin，默认 localhost 与 http://localhost:8080|
|DTROS_COMMISSION_FIRST_BPS、DTROS_COMMISSION_RENEW_BPS|可选，默认 1000 与 0。新邀请码快照的首单与续费返佣基点，0 至 10000|
|DTROS_COMMISSION_HOLD_HOURS|可选，默认 168。佣金冻结小时数，0 至 8760。冻结期用于覆盖退款窗口|
|DTROS_NODE_TOKEN_DAYS|可选，默认 365。新签发节点令牌（创建、轮换、注册）的有效天数，1 至 3650，已签发令牌不变|
|DTROS_PAY_WINDOW_MINUTES|可选，默认 30。外部支付把订单置为 paying 后的截止分钟数，5 至 1440，期间预留库存|
|DTROS_MAX_DEPOSIT|可选，默认 1000000000。单笔充值上限，按币种最小单位，1 至 1000000000000，所有币种共用|
|DTROS_NODE_OFFLINE_SECONDS|可选，默认 120。节点超过该秒数无心跳即由 Worker 置为离线，45 至 3600（节点每 15 秒心跳）|
|DTROS_NODE_DIST|可选，仅 API 使用。节点程序目录，含 node-linux-amd64 与 node-linux-arm64，供 GET /api/v1/node/dist/{arch} 下载。镜像内为 /app/dist。为空时下载返回 404|
|DTROS_ATTACHMENT_DIR|可选，仅 API 使用。工单附件目录，进程用户须可写。为空时附件上传和下载返回 503。Compose 挂载 attachments 卷到 /var/lib/dtros/attachments|
|DTROS_PAYMENT_SECRETS|可选。Mock 支付渠道验签密钥，格式 ref=十六进制,ref2=十六进制，每个至少 32 字节。引用名只含小写字母、数字、下划线和连字符。只在 API 进程需要|
|DTROS_TRUST_PROXY|默认 false。只在专网内由受信 Caddy 覆盖 X-Real-IP 后开启|
|DTROS_ADDRESS|HTTP 监听地址，默认 :8080，宿主开发建议 127.0.0.1:8080|
|DTROS_POOL_SIZE / DTROS_WORKERS|每进程池上限 6，Worker 并发 2|
|DTROS_VALKEY_ADDR|可选 host:port，启动探测失败则绕过|
|DTROS_PPROF_ADDRESS|默认关闭，临时诊断可为 API 指定 127.0.0.1:6060，Worker 指定 127.0.0.1:6061，不在开发 Compose 发布|
|DTROS_TRACING|默认 false，启用后 API 通过 OTEL_EXPORTER_OTLP_ENDPOINT 配置 OTLP HTTP，并接续请求的 W3C traceparent|
|PROMETHEUS_PORT|Compose monitoring profile 的 Prometheus 宿主端口，默认 9090，仅绑定 127.0.0.1|

指定数据库后依次运行 `make migrate`、`make status`，分别在两个终端执行 `go run ./cmd/api`、`go run ./cmd/worker`。Worker 启动及每分钟按唯一时间窗口清理一批过期超过 24 小时的邮箱验证记录，每批最多 500，超时 15 秒，最多 5 次尝试。同一周期还运行 sweep_subscriptions，过期待支付订单、落库到期订阅并补建流量周期，每批最多 500 条，并把超时的支付中订单置为过期、释放预留库存，每批最多 100 条。通过 SIGTERM 或 Ctrl+C 优雅停止。

- `make generate` 读取 database/migrations 和 database/queries，重新生成 database/generated。先修改 SQL，禁止改生成物。
- `make check` 编译四个入口并执行测试、vet、格式检查。竞态用 `make race`，静态检查用 `make lint vuln`。
- `make integration` 启用 integration 标签与竞态检测，默认启动 Testcontainers PostgreSQL 19。也可指定 DTROS_TEST_DATABASE_URL，需 CREATEDB 权限。测试创建随机数据库并在完成后删除，只能连接专用测试实例。
- `make sdk` 生成 TypeScript 契约客户端。CI 校验生成物是否漂移。
- 回退开发空库单步使用 `go run ./cmd/migrate down`。上线后以追加迁移为准。新增迁移同时更新版本数量测试、就绪条件、ER、数据字典和发布说明。

告警规则用 `make alerts` 验证，需要 PATH 中有 promtool（Prometheus 官方发行包自带，本项目验证使用 3.17.0，按官方 sha256sums.txt 校验）。

## 诊断和测试

- 使用命令前缀 DTROS_PPROF_ADDRESS=127.0.0.1:6060 启动本机 API 后，可运行 go tool pprof http://127.0.0.1:6060/debug/pprof/profile?seconds=15。完成后去掉变量并重启。不要将端口绑定到外网。
- make coverage 使用与 make integration 相同的测试库选择机制，输出 bin/core.cover。节点包需设置 DTROS_SINGBOX（sing-box 1.12 及以上的绝对路径）才运行真实 sing-box 端到端测试，否则 nodeagent 低于 85% 门槛。make load 仅对测试进程自己的 HTTP 服务施压。make bench 用于复现路由微基准。见 [实测数据](phase10.md)。
- 使用 Node 24 执行 node --test web/tests/*.test.js。直接打开 web/index.html 预览演示，真实登录用开发环境 /panel/。
