# 开发部署与恢复

依赖带 BuildKit 的 Docker 和 Compose。复制 .env.example 为 .env，POSTGRES_PASSWORD 填入至少 24 字节随机值的十六进制编码，禁止留空、提交或复用生产密码。另用 openssl rand -hex 32 生成独立的 DTROS_AUTH_KEYS。升级版本 9 的环境须先补齐该项。另为 DTROS_DB_MIGRATE_PASSWORD、DTROS_DB_API_PASSWORD、DTROS_DB_WORKER_PASSWORD 各生成独立随机值（至少 16 位）。PANEL_PORT 默认为 8080。已有数据库卷不会因修改 POSTGRES_PASSWORD 而重设超级用户口令；三个角色口令每次启动由 roles 服务重新写入。

```sh
docker compose config -q
docker compose pull postgres valkey mailpit
docker compose build migrate caddy
docker compose up -d --wait --pull never api worker caddy
docker compose ps -a
docker compose logs --tail 30 migrate worker api
curl --fail http://127.0.0.1:8080/health/ready
```

API、Worker、迁移器和管理员命令共享开发镜像，容器以 65532 身份运行。启动时先由一次性服务 dbcerts 签发或续签数据库私有 CA 与服务端证书（决策 0018），PostgreSQL 以 TLS 1.3 启动并拒绝明文 TCP。PostgreSQL 健康后由 roles 服务以超级用户执行 database/roles.sql 并设置角色口令，迁移器以 dtros_migrate 执行迁移，grants 服务再执行一次角色脚本，随后 API 以 dtros_api、Worker 以 dtros_worker 登录（决策 0014）。已有数据库卷首次运行时，脚本把旧超级用户建立的对象转给 dtros_owner。API 健康后启动 Caddy。Valkey 和数据库仅在 Compose 网络。Worker 以进程和 river_job 的完成状态核验。Mailpit 默认在 127.0.0.1:8025 捕获本地邮件，可用 MAILPIT_PORT 覆盖。仅供开发，严禁暴露。管理员初始化见[身份文档](identity.md)。停止用 `docker compose down`。不要加 -v。升级前备份，重新构建并核对 schema version。若服务名解析失败，检查 Docker 内置 DNS 与容器网络。

## 单机一键安装

在一台全新的 Debian 12/13 或 Ubuntu 22.04/24.04 服务器（amd64 或 arm64，建议 2 核 4 GB 起）上，把域名解析到本机，放行 TCP 80、443 与 UDP 443，取得仓库后在根目录以 root 执行：

```sh
DTROS_SMTP_PASSWORD='SMTP 口令' sh scripts/install-panel.sh --domain panel.example.com --email ops@example.com \
  --smtp-host smtp.example.com --smtp-from noreply@example.com --smtp-user noreply@example.com
```

脚本依次完成：检查 80/443 未被占用；缺少 Docker 时从 Docker 官方 apt 源安装 Docker Engine 与 Compose 插件；生成 .env（权限 600，随机生成数据库超级用户与三个角色口令、DTROS_AUTH_KEYS，已有值绝不覆盖），写入域名、证书邮箱与 SMTP，并把 COMPOSE_FILE 固定为 compose.yaml:compose.prod.yaml；构建镜像并启动；无管理员时交互创建首个 owner：显示 TOTP 二维码与密钥，校验验证器当前动态码，随机生成登录密码，只显示一次，管理员信息经标准输入交给容器，不落盘、不进命令行参数。

compose.prod.yaml 让 Caddy 使用 deployments/Caddyfile.prod：公开 80/443（含 HTTP/3），自动向 Let's Encrypt 申请证书并把 HTTP 跳转到 HTTPS，附加 HSTS；API 与 Worker 的 Origin 与 Passkey RP ID 设为该域名，改用真实 SMTP（强制 STARTTLS，不支持 465 隐式 TLS）。数据库、Valkey、API 仍只在 Compose 网络内，Mailpit 仍随 Worker 启动但只监听宿主回环。

可重复执行：升级时 git pull 后重新运行，密钥保留，已有管理员时跳过创建。--tls-internal 使用 Caddy 内部 CA，仅供测试；--skip-docker、--skip-build、--skip-admin 分别跳过对应步骤；DTROS_COMPOSE_PROJECT 指定其他 Compose 项目名，用于同机演练，避免复用已有数据卷。

尚未覆盖：防火墙自动配置、备份定时任务与异地同步的自动安装（加密备份脚本已提供，见下文）、监控告警接入、日志集中采集、无停机升级。数据库 TLS、连接上限与审计日志在开发与生产组合中相同，见下文。备份仍用下文 scripts/backup.sh。

## 数据库连接隔离

见[决策 0018](decisions/0018-database-isolation.md)。

- TLS：dbcerts 用 /app/dbcert 在 dbca 卷保存 CA 私钥（10 年），在 dbtls 卷签发服务端证书（397 天，SAN 为 postgres、localhost、127.0.0.1，私钥属主 70、权限 0600），把 CA 证书复制到 dbtrust 卷。每次 compose up 都会运行：证书缺失、不匹配或 30 天内到期才重签，roles 服务随后 reload。迁移器、API、Worker 与 roles 只读挂载 dbtrust，以 sslmode=verify-full 连接，application_name 分别为 dtros-migrate、dtros-api、dtros-worker、dtros-roles。DTROS_DATABASE_REQUIRE_TLS=true 使进程拒绝任何非 verify-full 的连接串。pg_hba 见 deployments/postgres/pg_hba.conf：容器内本地套接字 trust，TCP 只接受 hostssl + scram-sha-256。
- 连接上限：roles 服务按 DTROS_DB_MIGRATE_CONN_LIMIT、DTROS_DB_API_CONN_LIMIT、DTROS_DB_WORKER_CONN_LIMIT（默认 5、20、20）设置各角色 CONNECTION LIMIT。
- 轮换：

```sh
sh scripts/db-rotate.sh password api      # 也可为 worker、migrate、postgres
sh scripts/db-rotate.sh cert              # 重签服务端证书并 reload，客户端无需重启
```

口令轮换先写 .env 再由 roles 写入数据库，然后只重建对应进程。轮换 postgres 超级用户口令后，下次 compose up 会因环境变量变化重建数据库容器，应在维护窗口执行。已建立的连接不受影响，重建前连接池新建连接会认证失败，单实例下有数秒不可用，应在低峰执行。DTROS_ENV_FILE 可指定其他 env 文件，COMPOSE_PROJECT_NAME 指定项目名。dbca 卷丢失时下次启动会新建 CA 并重签，需重启全部客户端（`docker compose up -d --force-recreate migrate api worker`）。

- 审计日志：PostgreSQL 记录连接与认证、断开、DDL 与角色变更、锁等待，前缀含角色@库、application_name 与来源地址，经 `docker compose logs postgres` 查看。所有服务的容器日志单文件 10 MB、保留 5 个。尚未转发到集中采集。

## 加密备份与联合恢复

见[决策 0019](decisions/0019-encrypted-backup.md)。生产环境使用加密备份；下文明文 backup.sh 只供开发与临时使用。

1. 在离线或受信机器上生成密钥（任意装有 Docker 与面板镜像的机器均可，也可用官方 age v1.4.0 的 `age-keygen`，该版本默认生成后量子密钥）：

```sh
(umask 077; docker run --rm --network none dtros-panel:dev /app/seal keygen > dtros-backup.key)
```

私钥文件至少保存两份离线副本，不放在面板服务器上；丢失后全部备份无法恢复。把注释行中的公钥（age1pq1…）写入服务器 .env 的 DTROS_BACKUP_RECIPIENTS，可追加托管用的第二把公钥。

2. 备份（数据库与附件，明文不落盘）：

```sh
bash scripts/backup-encrypted.sh /var/backups/dtros
```

每次生成 `/var/backups/dtros/YYYYMMDDTHHMMSSZ/`，内含 db.dump.age、attachments.tar.age 与 manifest（迁移版本、密文大小与 SHA-256），默认保留最近 14 份（DTROS_BACKUP_KEEP）。目录内全是密文，可直接同步到异地，例如 root 的 crontab：

```cron
17 3 * * * cd /opt/dtros-panel && bash scripts/backup-encrypted.sh /var/backups/dtros >> /var/log/dtros-backup.log 2>&1 && rclone sync /var/backups/dtros remote:dtros-backup
```

3. 恢复演练（新库与新卷，不触碰线上数据）：

```sh
bash scripts/restore-encrypted.sh /var/backups/dtros/20261221T030000Z dtros_restored dtros-backup.key
```

脚本先核对 manifest，再把解密流交给 pg_restore（单事务）并执行 roles.sql，把附件解压到新卷 `<项目>_attachments_<新库名>`，然后要求恢复库的每条 attachments 记录都有同名、同大小的文件，最后运行 verify-restore.sh。缺失或大小不符时失败并保留新库与新卷供检查。切换到恢复数据需人工停止 API 与 Worker、改用新库与新卷后再启动，切换前隔离外部发送与真实支付。

## 备份与恢复演练

```sh
sh scripts/backup.sh dtros.dump
sh scripts/restore.sh dtros.dump dtros_restored
sh scripts/verify-restore.sh dtros_restored
```

监控：`docker compose --profile monitoring up -d prometheus` 启动 Prometheus，抓取容器网络内的 API 并加载 deployments/prometheus/alerts.yml，界面在 127.0.0.1:${PROMETHEUS_PORT:-9090}。仅供开发，严禁暴露。停止时同样带 `--profile monitoring` 执行 down。

restore.sh 不恢复属主与授权（--no-owner --no-acl），恢复后执行 database/roles.sql 重建属主与运行权限，因此目标集群没有 dtros_* 角色时也能恢复。

附件文件位于 attachments 卷，不在数据库备份中，需与数据库同时备份，恢复时两者时间点保持一致。备份使用 pg_dump 自定义格式且拒绝覆盖。仅恢复可信备份，在同一集群新建数据库，名称必须尚未被占用。失败后保留新库供检查。切换前对照每币种账目、订阅数量、队列状态与迁移版本，隔离外部发送和真实支付。备份文件另行加密并移出仓库。

当前是本地开发环境。数据库运行角色已拆分。正式部署需完成密钥和网络隔离、TLS、监控、自动备份与恢复演练。容器构建支持 linux/amd64、linux/arm64 目标，生产镜像发布和资源压测在后续阶段。

## 管理页与恢复核对

Dockerfile.frontend 使用 Node 24 和锁定的 pnpm 在构建阶段生成静态文件，最终镜像仅保留 Caddy 与页面。根路径为官网，/app 和 /admin 支持深链接，/panel/ 保留独立工具。升级页面后重新构建 caddy 并执行 compose up。静态文件与 API 同源，禁止单独把开发端口映射到公网。默认不映射诊断监听器。生产域名与证书配置仍待独立验收。

verify-restore.sh 只在指定恢复库开启只读事务，检查当前版本 22、River 表、账本平衡触发器、分录合计、已激活策略与回执摘要。核对返回的聚合数与备份时的记录。脚本不会切换数据库、启动恢复库的 Worker、恢复附件或验证密钥。演练时保持恢复库隔离，避免重发邮件与支付请求。
