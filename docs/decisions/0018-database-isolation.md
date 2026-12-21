# 0018 数据库连接隔离：TLS、连接上限、口令轮换与审计日志

状态：已采纳

## 背景

决策 0014 拆分了数据库角色，但遗留四项：迁移器、API、Worker 与 PostgreSQL 之间是明文连接（sslmode=disable），任何进程都可以占满连接，口令没有轮换流程，数据库侧也没有连接与结构变更日志。单机 Compose 中数据库只在 Compose 网络内，但同网络的任何容器（包括被攻破的 Caddy 或 Valkey）都能嗅探或冒充数据库；运营者改用外部托管数据库时，明文连接会直接经过公网或机房网络。

## 决定

### TLS（sslmode=verify-full）

- 新命令 `cmd/dbcert`（逻辑在 `internal/platform/dbtls`，只用 Go 标准库，不引入依赖）签发私有 CA 与服务端证书。PostgreSQL 官方 Alpine 镜像不带 openssl，因此不用脚本签发。
  - CA：ECDSA P-256，有效期 10 年，`MaxPathLen 0`，私钥只在 `dbca` 卷中，仅 dbcerts 服务挂载。
  - 服务端证书：ECDSA P-256，有效期 397 天，SAN 为 `postgres`、`localhost`、`127.0.0.1`，可用 `-host` 追加。私钥与证书在 `dbtls` 卷中，属主改为 PostgreSQL 容器用户 70，私钥 0600，只读挂载给 postgres。
  - 信任文件：CA 证书复制到 `dbtrust` 卷（0644），只读挂载给 roles、grants、migrate、api、worker。客户端不接触任何私钥。
- 每次 `compose up` 先运行一次性服务 dbcerts：CA 缺失或无法解析时新建 CA（随后服务端证书必然重签，信任文件同步更新）；服务端证书缺失、不是当前 CA 签发、SAN 与参数不一致或 30 天内到期时重签；`-rotate` 强制重签。写入均为同目录临时文件加 rename，不会留下半个文件。输出只含指纹与到期时间。
- roles 与 grants 服务（db-roles.sh）末尾执行 `pg_reload_conf()`，重签的证书在下一次连接生效，已有连接不受影响。CA 变化（仅在 dbca 卷丢失或 CA 临近到期时发生）后，客户端进程须重建才会读取新信任文件，compose up 不会自动重建已在运行的进程，命令见部署文档。
- PostgreSQL 以 `ssl=on`、`ssl_min_protocol_version=TLSv1.3` 启动，`hba_file` 指向 [deployments/postgres/pg_hba.conf](../../deployments/postgres/pg_hba.conf)：容器内本地套接字保持 trust（备份、恢复与健康检查经 `docker compose exec`）；TCP 只接受 `hostssl` + `scram-sha-256`，其余 TCP 一律 reject。
- 连接串使用 `sslmode=verify-full&sslrootcert=/etc/dtros/db-ca/ca.crt&application_name=dtros-<进程>`。新配置项 `database_require_tls`（DTROS_DATABASE_REQUIRE_TLS）为真时，`database.Open` 解析连接串后检查主连接与全部回退连接都启用 TLS 且校验证书与主机名，否则拒绝启动（`require`、`verify-ca`、`prefer` 都不满足）。Compose 设为 true，本地 `go run` 与集成测试默认 false。
- 外部托管数据库：把 DTROS_DATABASE_URL 指向托管实例，sslrootcert 指向服务商 CA 文件，保持 `database_require_tls`；dbcerts 与 Compose 内的 postgres 不再使用。

### 连接上限

- 由 db-roles.sh 按部署设置 `ALTER ROLE … CONNECTION LIMIT`，取自 DTROS_DB_MIGRATE_CONN_LIMIT、DTROS_DB_API_CONN_LIMIT、DTROS_DB_WORKER_CONN_LIMIT，默认 5、20、20，允许 1–500。不写进 roles.sql：上限取决于各部署的连接池大小，roles.sql 只描述权限。
- 默认值按连接池 6（pool_size）估算：API 进程 6，加上在 api 容器内执行的管理员命令 6，以及重建时新旧进程短暂并存，仍低于 20。三项合计 45，低于 PostgreSQL 默认 max_connections 100 减去为超级用户保留的 3 个，超级用户的备份与应急连接不受业务进程挤占。调大 pool_size 时同步调大上限。

### 口令轮换

- [scripts/db-rotate.sh](../../scripts/db-rotate.sh) `password <migrate|api|worker|postgres>`：用 /dev/urandom 生成 48 位十六进制新口令，原子改写 .env（0600），再以 `docker compose run --rm roles` 写入数据库，最后只重建受影响的进程（api 或 worker；migrate 无常驻进程）。新口令不出现在命令行参数与日志中，设置会话关闭语句日志。
- 已建立的连接不受口令变更影响，连接池新建连接在进程重建前会认证失败，单实例下有数秒不可用，适合在低峰执行。需要零中断时再引入双角色交替，当前不做。
- `postgres`（引导超级用户 dtros）经容器内本地套接字修改，随后更新 .env 中的 POSTGRES_PASSWORD，roles 服务下次运行即使用新口令。POSTGRES_PASSWORD 是 postgres 服务的环境变量，下次 `compose up` 会重建数据库容器（数据卷不变），演练中 Worker 断连约 6 秒后自动重连，因此应在维护窗口执行。
- `cert`：以 `-rotate` 重签服务端证书并 reload，客户端无需重启。

### 审计日志

- PostgreSQL 记录连接与认证（`log_connections`）、断开（`log_disconnections`）、全部 DDL 与角色变更（`log_statement=ddl`）、锁等待（`log_lock_waits`），行前缀含时间、进程号、角色@库、application_name 与客户端地址，因此可以区分迁移器、API、Worker 与管理员命令。设置口令的会话关闭语句日志，口令不进入日志；错误日志不记录绑定参数（log_parameter_max_length_on_error 保持 0）。
- 所有 Compose 服务改用带轮转的 json-file 日志（单文件 10 MB，保留 5 个），防止日志写满磁盘。日志仍在本机，经 `docker compose logs` 查看；转发到集中采集与留存期限尚未实施。业务审计仍是库内 audit_events。

## 后果

- 新增 dbca、dbtls、dbtrust 三个卷。dbca 丢失时下次启动会新建 CA 并重签，重启全部客户端即可恢复，因此不需要备份；dbtls 与 dbtrust 同理可再生。
- 已有部署升级时 postgres 因启动参数变化被重建（数据卷不变），各进程改用 TLS 连接，不需要改 .env。
- 未覆盖：CA 轮换期间新旧 CA 并存的无中断流程、客户端证书认证、pgaudit 等对象级审计（需新扩展）、日志集中采集与留存、跨主机数据库网络隔离。
