# 开发部署与恢复

依赖带 BuildKit 的 Docker 和 Compose。复制 .env.example 为 .env，POSTGRES_PASSWORD 填入至少 24 字节随机值的十六进制编码，禁止留空、提交或复用生产密码。另用 openssl rand -hex 32 生成独立的 DTROS_AUTH_KEYS。升级版本 9 的环境须先补齐该项。PANEL_PORT 默认为 8080。已有数据库卷不会因修改环境变量而重设口令。

```sh
docker compose config -q
docker compose pull postgres valkey mailpit
docker compose build migrate caddy
docker compose up -d --wait --pull never api worker caddy
docker compose ps -a
docker compose logs --tail 30 migrate worker api
curl --fail http://127.0.0.1:8080/health/ready
```

API、Worker、迁移器和管理员命令共享开发镜像，容器以 65532 身份运行。PostgreSQL 健康后执行迁移，成功后启动 API 和 Worker，API 健康后启动 Caddy。Valkey 和数据库仅在 Compose 网络。Worker 以进程和 river_job 的完成状态核验。Mailpit 默认在 127.0.0.1:8025 捕获本地邮件，可用 MAILPIT_PORT 覆盖。仅供开发，严禁暴露。管理员初始化见[身份文档](identity.md)。停止用 `docker compose down`。不要加 -v。升级前备份，重新构建并核对 schema version。若服务名解析失败，检查 Docker 内置 DNS 与容器网络。

## 备份与恢复演练

```sh
sh scripts/backup.sh dtros.dump
sh scripts/restore.sh dtros.dump dtros_restored
sh scripts/verify-restore.sh dtros_restored
```

监控：`docker compose --profile monitoring up -d prometheus` 启动 Prometheus，抓取容器网络内的 API 并加载 deployments/prometheus/alerts.yml，界面在 127.0.0.1:${PROMETHEUS_PORT:-9090}。仅供开发，严禁暴露。停止时同样带 `--profile monitoring` 执行 down。

附件文件位于 attachments 卷，不在数据库备份中，需与数据库同时备份，恢复时两者时间点保持一致。备份使用 pg_dump 自定义格式且拒绝覆盖。仅恢复可信备份，在同一集群新建数据库，名称必须尚未被占用。失败后保留新库供检查。切换前对照每币种账目、订阅数量、队列状态与迁移版本，隔离外部发送和真实支付。备份文件另行加密并移出仓库。

当前是本地开发环境。正式部署需完成独立运行角色、密钥和网络隔离、TLS、监控、自动备份与恢复演练。容器构建支持 linux/amd64、linux/arm64 目标，生产镜像发布和资源压测在后续阶段。

## 管理页与恢复核对

Dockerfile.frontend 使用 Node 24 和锁定的 pnpm 在构建阶段生成静态文件，最终镜像仅保留 Caddy 与页面。根路径为官网，/app 和 /admin 支持深链接，/panel/ 保留独立工具。升级页面后重新构建 caddy 并执行 compose up。静态文件与 API 同源，禁止单独把开发端口映射到公网。默认不映射诊断监听器。生产域名与证书配置仍待独立验收。

verify-restore.sh 只在指定恢复库开启只读事务，检查当前版本 18、River 表、账本平衡触发器、分录合计、已激活策略与回执摘要。核对返回的聚合数与备份时的记录。脚本不会切换数据库、启动恢复库的 Worker、恢复附件或验证密钥。演练时保持恢复库隔离，避免重发邮件与支付请求。
