# API 契约

[OpenAPI 3.1.2](../api/openapi.yaml) 仅包含已注册接口。JSON 统一返回 code 和 request_id，响应头 X-Request-ID 由服务端生成，不采信外部传入值。禁止缓存。未注册路由返回 404 not_found，方法不符返回 405 method_not_allowed，未处理异常返回 500 internal_error。

|GET 路径|结果|边界|
|---|---|---|
|/health/live|200 ok|进程可响应|
|/health/ready|200 ok 或 503 unavailable|限时 2 秒检查 PostgreSQL 版本、River 作业表、末批应用表与分录校验函数。缓存故障不阻止就绪|
|/metrics|200 Prometheus 文本|仅容器内网。Caddy 拒绝公开访问|

## 身份与权限

已实现 38 个身份与权限操作，另有三个基础设施接口。[流程、必填凭证与管理员初始化](identity.md)和 [OpenAPI](../api/openapi.yaml) 共同描述接口。JSON 成功体包含 code、request_id 和 data。失败只返回 code 与 request_id。参数错误 400，认证失败 401，权限不足 403，资源不存在或不属于当前账户 404，冲突 409，超限 413，非 JSON 415，频率限制 429，服务暂不可用 503。429 含 Retry-After。无请求体的 POST 不发送空对象。

认证请求体上限 64 KiB，其他全局读取上限 1 MiB。严格拒绝未声明字段和尾随 JSON。认证操作设 10 秒上下文。默认无 CORS。已注册的路径以契约为准。

## 套餐与订阅

Phase 4 新增 16 个操作，/api/v1 共 54 个。[接入说明](subscriptions.md) 列出管理端发布、上下架、试用、订阅状态、密钥、设备、历史、付费意图和订阅拉取。路径中的 {plan}、{subscription} 必须是 UUID，格式错误返回 400。付费意图要求 Idempotency-Key 请求头。订阅拉取不接受 Bearer，改用 X-Subscription-Key 与 X-Device-ID，所有拒绝原因统一返回 401。

## 钱包与支付

Phase 5 新增 16 个操作，并在 /api/v1/orders 增加 GET，/api/v1 共 70 个。[接入说明](billing.md) 列出钱包、充值、余额与外部支付、取消、退款、渠道管理和对账。渠道回调 POST /payments/callback/{channel} 不使用 Bearer，按原始报文验签，上限 64 KiB，成功只返回 code 与 request_id。余额不足、库存不足和状态不符均返回 409。

## 节点、路由与流量

Phase 6 新增 17 个操作，/api/v1 共 87 个。[接入说明](nodes.md) 列出节点管理、节点组成员、路由策略草稿、发布与回执，节点心跳、用户列表、路由快照和流量上报，以及用户小时用量。/node/ 下的接口使用 Authorization: Node 令牌，OpenAPI 中为 Node 安全方案。流量上报逐条返回结果，单条被拒不影响整批的 200 状态。工单在后续阶段接入。

## 优惠券与推广

Phase 7 新增 16 个操作，/api/v1 共 103 个。[接入说明](promotion.md) 列出优惠券管理与下单用券、邀请码、佣金、转入钱包、提现开关、提现申请与审核。POST /orders 新增可选 coupon 字段，下单与充值结果新增 discount。不适用的券统一 409，提现关闭时申请返回 403。

## 工单、公告与通知

Phase 8 新增 24 个操作，/api/v1 共 127 个。[接入说明](support.md) 列出工单、附件、公告、站内信、通知模板和投递记录。附件上传和下载使用原始字节而非 JSON，上传上限 5 MiB，其余接口的请求体仍限制为 1 MiB。公告列表 GET /announcements 无需登录。

## 统计报表

Phase 9 新增 8 个操作，/api/v1 共 135 个。[接入说明](reports.md) 列出平台快照、财务日报、运营趋势、推广报表、三种 CSV 导出和管理端用户详情。CSV 接口返回 text/csv 而非 JSON 信封，分页游标在 X-Next-Cursor 响应头。

运行 `make sdk` 从契约重新生成类型并做严格类型检查。[客户端](../api/sdk/index.ts) 使用 openapi-fetch，导入 createPanelClient 后可调用 client.GET("/health/ready")。openapi-typescript 7.13.0 的 peer 约束为 TypeScript 5.x，选择该系列稳定版 5.9.3。

## 路由管理网页

Phase 10 沿用 135 个业务操作和 3 个基础设施接口。/panel/ 为 Caddy 静态路径，当时根路径重定向到 /panel/，现已改为官网。页面使用 /api/v1/admin/auth 和 /api/v1/admin/routing 现有接口，见 [接入说明](../web/README.md)。诊断路径不属于公开接口。

## 0.11.0 浏览器工作区

共 148 个业务操作，新增的 13 项包括站点读取和发布、管理员身份及分页数据、订单计价、订阅节点、消息全部已读、两类设备命名与两项导入接口。参见[接口映射](frontend-api-mapping.md)和[浏览器刷新](identity.md)。客户端配置下载直接返回文件。工单创建支持可选 refund_order_id，订单概要返回对应的 refund_tickets 和最近支付的 external_id。
