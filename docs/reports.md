# 统计报表、监控与追踪

Phase 9 交付管理统计、趋势、CSV 导出、用户详情、业务指标、告警规则和链路追踪。设计依据见 [决策 0009](decisions/0009-reports.md)。报表接口需要 reports.read，用户详情需要 users.read。

## 区间参数

报表接口共用 `from`、`to`（YYYY-MM-DD，两端都包含）和 `tz`（IANA 时区，缺省 UTC）。缺省为截至今天的 30 天，最长 366 天。时区须同时被服务端和数据库认可，非法日期、倒置区间和超长区间返回 400。日期按所选时区切分，返回的 `since`、`until` 为对应的 UTC 时刻（左闭右开）。

## 接口

|路径|内容|
|---|---|
|GET /admin/reports/overview|当前快照：用户状态计数、有效订阅、每币种钱包、冻结、佣金、收入、支出、清算余额与 `balanced`（该币种全部分录合计为 0）、待处理提现、运营计数、队列积压|
|GET /admin/reports/finance?currency=|每日每币种：gross 收入、refunds 退款、net 净收入、paid_orders、deposits 充值到账、commission 佣金支出、payouts 提现打款；totals 每币种合计|
|GET /admin/reports/activity|每日新用户、付费订单、试用领取、新工单、计费流量（Byte），空日期补 0|
|GET /admin/reports/promotion|新增邀请数，按优惠券的使用次数和折扣合计（前 100），佣金按币种和状态合计|
|GET /admin/reports/finance.csv|财务日报 CSV|
|GET /admin/reports/orders.csv?state=&currency=&cursor=&limit=|订单明细 CSV|
|GET /admin/reports/commissions.csv?state=&currency=&cursor=&limit=|佣金明细 CSV|
|GET /admin/users/{user}|用户资料、最近 50 个订阅、各币种各科目余额、最近 20 个订单、未关闭工单数|

财务数字全部来自账本，与订单表无关，不同币种不相加。金额、Byte 以字符串返回。

## CSV

响应为 `text/csv; charset=utf-8`，带 UTF-8 BOM，首行为表头。明细按 ID 升序，每次最多 5000 行（limit 可调小），还有下一页时响应头带 `X-Next-Cursor`，把它作为 cursor 再次请求。文本单元格以 `=`、`+`、`-`、`@`、制表符或回车开头时加单引号前缀。CSV 只含用户 ID，不含邮箱。每次成功导出写一条 report.export 审计。

## 业务指标与告警

API 的 /metrics（仅容器网络）新增：

|指标|含义|
|---|---|
|dtros_business_up|最近一次业务指标查询是否成功|
|dtros_queue_jobs{state}|River 任务数，discarded 为 24 小时内|
|dtros_notifications{state}|待投递与 24 小时内失败的外部通知|
|dtros_orders_paying_overdue|过期 5 分钟仍为 paying 的订单|
|dtros_reconciliations_open|未处理对账差异|
|dtros_traffic_reports_stalled|超过 10 分钟未结算的流量报告|
|dtros_withdrawals_open|待处理提现|
|dtros_nodes{status}、dtros_tickets{state}|节点与未关闭工单|

采集器单次查询限时 2 秒，结果缓存 15 秒。告警规则在 [alerts.yml](../deployments/prometheus/alerts.yml)，覆盖 API 不可抓取、业务指标失败、P95 延迟、队列积压、任务丢弃、通知失败、支付卡单、对账差异、流量停滞和全部节点离线。`make alerts` 需要 promtool，运行规则检查和 [单元测试](../deployments/prometheus/alerts_test.yml)。开发 Compose 的 monitoring profile 启动 Prometheus，见[部署](deployment.md)。阈值是开发基线，告警通知路由（Alertmanager）尚未配置。

## 追踪

DTROS_TRACING=true 时 API 通过 OTEL_EXPORTER_OTLP_ENDPOINT 以 OTLP HTTP 导出。请求头中的 W3C `traceparent` 会被接续，服务端 span 以路由模板命名（未匹配为 unmatched），带 http.request.method、http.route、http.response.status_code 和 dtros.request_id，5xx 标为错误。失败请求日志在采样时附带 trace_id。数据库、Worker 任务和出站 SMTP 尚无 span。
