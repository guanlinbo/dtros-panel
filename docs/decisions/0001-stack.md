# 0001 技术调研与稳定版基线

2026-12-20，采用。按官方发布页、模块标签与 go.mod 的最低 Go 版本交叉核对，直接依赖锁定在 go.mod，传递依赖校验见 go.sum。版本变化时重跑迁移和竞态测试。

|组件|选择与证据|约束|
|---|---|---|
|[Go](https://go.dev/dl/) 1.27.5、[Chi](https://github.com/go-chi/chi/releases/tag/v5.5.0) v5.5.0|net/http、[slog](https://pkg.go.dev/log/slog)、context 同工具链|标准库中间件和显式依赖|
|[PostgreSQL](https://www.postgresql.org/support/versioning/) 19.0|[原生 uuidv7](https://www.postgresql.org/docs/19/functions-uuid.html)、分区和约束触发器|不要求扩展。PG 19 镜像卷挂载在 /var/lib/postgresql|
|[pgx](https://github.com/jackc/pgx/tags) v5.13.0、[sqlc](https://github.com/sqlc-dev/sqlc/releases/tag/v1.31.1) v1.31.1|[pgx/v5 生成器](https://docs.sqlc.dev/en/latest/guides/using-go-and-pgx.html)|pgx 的 latest Release 指向较早标签，按稳定模块标签选择|
|[Goose](https://github.com/pressly/goose/releases/tag/v3.30.2) v3.30.2、[River](https://github.com/riverqueue/river/releases/tag/v0.51.3) v0.51.3|前者要求 pgx ≥5.12，后者 ≥5.11，均要求 Go ≥1.26|[队列迁移](https://riverqueue.com/docs/migrations)随应用迁移部署，使用 riverpgxv5|
|[Valkey](https://github.com/valkey-io/valkey/releases/tag/9.2.2) 9.2.2、[valkey-go](https://github.com/valkey-io/valkey-go/releases/tag/v1.0.81) v1.0.81|仅作可丢失缓存|允许降级|
|[Koanf](https://github.com/knadh/koanf/releases/tag/v2.4.1) v2.4.1|YAML 和环境变量|启动时校验|
|[OpenTelemetry](https://github.com/open-telemetry/opentelemetry-go/releases/tag/v1.48.0) v1.48.0、[Prometheus Go](https://github.com/prometheus/client_golang/releases/tag/v1.25.0) v1.25.0|链路与指标分开|显式 provider 和 registry|
|[OpenAPI](https://spec.openapis.org/oas/v3.1.2.html) 3.1.2|按指定的 3.1 系列|SDK 跟随契约|
|[JWT](https://github.com/golang-jwt/jwt/releases/tag/v5.4.0) v5.4.0、[Argon2id](https://pkg.go.dev/golang.org/x/crypto/argon2) x/crypto v0.62.0|Phase 3 复核后引入|刷新凭证使用独立随机值|
|[Docker Compose](https://github.com/docker/compose/releases/tag/v5.8.1) v5.8.1、[Caddy](https://github.com/caddyserver/caddy/releases/tag/v2.11.9) 2.11.9|[健康依赖](https://docs.docker.com/compose/how-tos/startup-order/)|开发机仅代理端口绑定回环|
|[Actions](https://docs.github.com/en/actions)、[lint](https://github.com/golangci/golangci-lint/releases/tag/v2.16.0) v2.16.0、[Testcontainers](https://github.com/testcontainers/testcontainers-go/releases/tag/v0.45.0) v0.45.0|checkout v7.0.1、setup-go v7.1.0、x/vuln v1.11.0|Linux CI 需要 Docker|

## 参考项目边界

[V2Board 依赖](https://github.com/v2board/v2board/blob/master/composer.json)使用 Laravel 8 和 Horizon，[XBoard 依赖](https://github.com/cedar2025/Xboard/blob/master/composer.json)使用 Laravel 12、Horizon、Octane。对比两者的[开通入口](https://github.com/v2board/v2board/blob/master/app/Services/OrderService.php)和[订单事务](https://github.com/cedar2025/Xboard/blob/master/app/Services/OrderService.php)，需防止重复开通、并发结算和修改套餐污染已有权益。这里以独立订阅为授权主体，用不可变版本、交易分录、唯一履约和事务队列解决。未移植其代码或表结构。
