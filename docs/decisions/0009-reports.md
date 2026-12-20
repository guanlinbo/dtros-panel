# 0009 管理统计、报表、监控告警与追踪

状态：已采纳 · 2026-12-20

## 背景

Phase 9 要求管理统计、趋势、CSV、监控告警和追踪联调，并按币种复核报表。现有数据已足够计算，不新增表。同类面板通常在仪表盘直接汇总订单表，这会把未完成、已退款和不同币种的订单混在一起。

## 决定

- 财务口径以账本为准，不读订单金额。按凭证时间（ledger_transactions.created_at，即入账事务开始时间）和币种分组：
  - 收入：revenue 科目正向分录；退款：revenue 科目负向分录取绝对值；净收入 = 收入 − 退款。
  - 充值到账：payment 凭证中用户 available 科目的分录；佣金支出：expense 科目分录取相反数（冲正后自然抵减）；提现打款：withdraw_paid 凭证中 clearing 科目的分录。
  - 付费订单数为收入凭证张数。不同币种永不相加，没有汇率换算。
- 日分组按管理员给定的 IANA 时区（缺省 UTC），区间为左闭右开，最长 366 天。时区由 PostgreSQL 的 pg_timezone_names 校验。
- 快照指标（用户状态、有效订阅、钱包余额、待审提现、未处理对账、未关闭工单、节点状态、队列积压）按当前时刻计算，余额来自分录合计。
- 运营趋势：新用户、付费订单、试用领取、新工单、计费流量（traffic_rollups 小时粒度）。
- 推广报表：区间内按优惠券统计已使用次数和各币种折扣合计，佣金按状态与币种合计。
- CSV：财务日报、订单明细和佣金明细。订单与佣金明细与列表使用同一组过滤条件，按 ID 键集分页，每次最多 5000 行，下一页游标放在 X-Next-Cursor 响应头。文本单元格以 =、+、-、@、制表符或回车开头时加单引号前缀，防止表格公式注入。数值列不加前缀。CSV 不含邮箱等个人信息，只含用户 ID。每次导出写审计 report.export（不要求动态码，但核对会话与权限）。
- 新增权限 reports.read，授予 owner。管理端用户详情沿用 users.read，返回资料、订阅、各币种余额和最近 20 个订单，补上 Phase 4、5 遗留的客服查询需求，代管操作仍未开放。
- 监控：API 的 /metrics 增加业务指标，由采集器在抓取时查询数据库，单次 2 秒超时、结果缓存 15 秒。查询失败时 dtros_business_up 为 0，不阻塞其他指标。告警规则写在 deployments/prometheus/alerts.yml，用 promtool check rules 与 promtool test rules 验证。开发 Compose 以 monitoring profile 提供 Prometheus，默认不启动。
- 追踪：HTTP 中间件按 W3C Trace Context 提取上游 traceparent，服务端 span 以路由模板命名，记录方法、路由、状态码，5xx 标记为错误。失败请求日志附带 trace_id。外部传入的 trace ID 只影响关联，不影响授权。联调以本地 OTLP HTTP 接收端解码导出的 protobuf 为准；数据库与 Worker 任务 span 需引入新依赖，暂不实现。

## 迁移 016

- 权限 reports.read。
- 索引 ledger_time (created_at, currency)、user_time (created_at)、order_time (created_at, id)、rollup_time (grain, bucket)、ticket_time (created_at)。
- 不新增表或外键，ER 图不变。

## 影响

报表与账本始终一致，测试可直接用全账本合计复核。凭证时间与订单完成时间可能有毫秒级差异，跨日边界以凭证为准。按时区分组的查询无法用索引覆盖分组表达式，依靠时间范围索引过滤，366 天为上限。
