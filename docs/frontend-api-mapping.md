# 前端与 API 对应关系

按[页面清单](frontend-pages.md)中的接口组查找。路径与方法来自 [OpenAPI](../api/openapi.yaml)，包含 148 个业务操作和三个基础设施操作。一个接口组列出关联资源的所有方法，具体页面只调用所需方法。所有站内页面共享站点配置，登录工作区另外使用对应会话组。

|接口组|请求|
|---|---|
|官网|`GET /api/v1/site`|
|价格|`GET /api/v1/plans`|
|健康|`GET /health/live`<br>`GET /health/ready`|
|公告|`GET /api/v1/announcements`|
|登录|`POST /api/v1/auth/login`<br>`POST /api/v1/auth/google/begin`<br>`POST /api/v1/auth/passkey/begin`<br>`POST /api/v1/auth/passkey/finish`|
|注册|`POST /api/v1/auth/code`<br>`POST /api/v1/auth/register`|
|找回|`POST /api/v1/auth/code`<br>`POST /api/v1/auth/reset`|
|外部回调|`POST /api/v1/auth/google/finish`<br>`POST /api/v1/user/google/finish`|
|管理员登录|`POST /api/v1/admin/auth/login`|
|用户会话|`POST /api/v1/auth/refresh`<br>`POST /api/v1/auth/logout`|
|管理会话|`POST /api/v1/admin/auth/refresh`<br>`POST /api/v1/admin/auth/logout`<br>`GET /api/v1/admin/me`|
|概览|`GET/PATCH /api/v1/user/profile`<br>`GET /api/v1/subscriptions`<br>`GET /api/v1/subscriptions/{subscription}/history`<br>`POST/GET /api/v1/orders`<br>`GET /api/v1/wallet`<br>`GET /api/v1/subscriptions/{subscription}/usage`<br>`GET/POST /api/v1/tickets`<br>`GET /api/v1/announcements`|
|订阅|`GET /api/v1/subscriptions`<br>`GET /api/v1/subscriptions/{subscription}`<br>`GET /api/v1/subscriptions/{subscription}/history`<br>`POST /api/v1/subscriptions/{subscription}/state`<br>`POST /api/v1/subscriptions/{subscription}/key`<br>`POST/GET /api/v1/orders`|
|订阅客户端|`GET /api/v1/subscription/feed`<br>`GET /api/v1/subscriptions/{subscription}/imports`<br>`GET /api/v1/subscription/import/{format}/{token}`|
|商店|`GET /api/v1/plans`<br>`POST /api/v1/subscriptions/trial`<br>`GET /api/v1/subscriptions`<br>`POST/GET /api/v1/orders`|
|流量|`GET /api/v1/subscriptions`<br>`GET /api/v1/subscriptions/{subscription}`<br>`GET /api/v1/subscriptions/{subscription}/usage`<br>`GET /api/v1/subscriptions/{subscription}/nodes`|
|节点|`GET /api/v1/subscriptions`<br>`GET /api/v1/subscriptions/{subscription}`<br>`GET /api/v1/subscriptions/{subscription}/nodes`|
|授权设备|`GET /api/v1/subscriptions`<br>`GET /api/v1/subscriptions/{subscription}`<br>`GET /api/v1/subscriptions/{subscription}/history`<br>`POST /api/v1/subscriptions/{subscription}/devices/revoke`<br>`PATCH /api/v1/subscriptions/{subscription}/devices/{device}`|
|订单|`POST/GET /api/v1/orders`|
|支付|`GET /api/v1/payment-channels`<br>`GET /api/v1/wallet`<br>`GET /api/v1/orders/{order}`<br>`POST /api/v1/orders/{order}/pay-balance`<br>`POST /api/v1/orders/{order}/payments`<br>`POST /api/v1/orders/{order}/cancel`<br>`GET /api/v1/orders/{order}/summary`|
|钱包|`GET /api/v1/payment-channels`<br>`GET /api/v1/wallet`<br>`GET /api/v1/wallet/entries`<br>`POST /api/v1/wallet/deposits`|
|推广|`GET/POST /api/v1/invites`<br>`GET /api/v1/affiliate`<br>`GET /api/v1/affiliate/commissions`<br>`POST /api/v1/affiliate/transfers`<br>`GET/POST /api/v1/affiliate/withdrawals`|
|工单|`GET/POST /api/v1/tickets`|
|工单详情|`GET /api/v1/tickets/{ticket}`<br>`POST /api/v1/tickets/{ticket}/messages`<br>`POST /api/v1/tickets/{ticket}/close`<br>`POST /api/v1/tickets/{ticket}/messages/{message}/attachments`<br>`GET /api/v1/tickets/{ticket}/attachments/{attachment}`|
|退款申请|`GET /api/v1/orders/{order}`<br>`GET/POST /api/v1/tickets`|
|站内信|`GET /api/v1/announcements`<br>`GET /api/v1/notifications`<br>`POST /api/v1/notifications/{notification}/read`<br>`POST /api/v1/notifications/read-all`|
|账号|`POST /api/v1/auth/logout-all`<br>`GET/PATCH /api/v1/user/profile`<br>`GET /api/v1/user/login-history`<br>`GET /api/v1/devices`<br>`POST /api/v1/devices/revoke`<br>`POST /api/v1/user/password`<br>`POST /api/v1/user/email/code`<br>`POST /api/v1/user/email`<br>`POST /api/v1/user/close`<br>`POST /api/v1/user/totp/begin`<br>`POST /api/v1/user/totp/enable`<br>`POST /api/v1/user/totp/disable`<br>`GET /api/v1/user/identities`<br>`POST /api/v1/user/identities/unlink`<br>`POST /api/v1/user/google/begin`<br>`POST /api/v1/user/passkey/begin`<br>`POST /api/v1/user/passkey/finish`<br>`PATCH /api/v1/devices/{session}`|
|运营|`GET /api/v1/admin/orders`（需 billing.manage）<br>`GET /api/v1/admin/reports/overview`<br>`GET /api/v1/admin/reports/finance`<br>`GET /api/v1/admin/reports/activity`|
|用户管理|`GET /api/v1/admin/users`<br>`POST /api/v1/admin/users/status`|
|用户详情|`GET /api/v1/admin/users/{user}`|
|订阅管理|`GET /api/v1/admin/subscriptions`|
|套餐管理|`GET/POST /api/v1/admin/plans`<br>`PATCH /api/v1/admin/plans/{plan}`<br>`GET /api/v1/admin/plans/{plan}/versions`<br>`GET/POST /api/v1/admin/node-groups`|
|节点管理|`GET/POST /api/v1/admin/nodes`<br>`PATCH /api/v1/admin/nodes/{node}`<br>`POST /api/v1/admin/nodes/{node}/credential`<br>`POST /api/v1/admin/node-groups/{group}/members`|
|访问策略|`GET/POST /api/v1/admin/routing/policies`<br>`GET/POST /api/v1/admin/routing/policies/{policy}/versions`<br>`POST /api/v1/admin/routing/versions/{version}/publish`<br>`GET /api/v1/admin/routing/versions/{version}/receipts`|
|财务|`GET/POST /api/v1/admin/payment-channels`<br>`PATCH /api/v1/admin/payment-channels/{channel}`<br>`POST /api/v1/admin/orders/{order}/refund`<br>`GET /api/v1/admin/reconciliations`<br>`POST /api/v1/admin/reconciliations/{reconciliation}/resolve`<br>`GET /api/v1/admin/orders`|
|报表|`GET /api/v1/admin/reports/finance`<br>`GET /api/v1/admin/reports/activity`<br>`GET /api/v1/admin/reports/promotion`<br>`GET /api/v1/admin/reports/finance.csv`<br>`GET /api/v1/admin/reports/orders.csv`<br>`GET /api/v1/admin/reports/commissions.csv`|
|营销|`GET/POST /api/v1/admin/coupons`<br>`POST /api/v1/admin/coupons/{coupon}/disable`<br>`PATCH /api/v1/admin/invites/{invite}`<br>`GET/PUT /api/v1/admin/affiliate/settings`<br>`GET /api/v1/admin/withdrawals`<br>`GET /api/v1/admin/withdrawals/{withdrawal}`<br>`POST /api/v1/admin/withdrawals/{withdrawal}/review`|
|客服|`GET /api/v1/admin/tickets`|
|客服详情|`GET /api/v1/admin/tickets/{ticket}`<br>`POST /api/v1/admin/tickets/{ticket}/messages`<br>`POST /api/v1/admin/tickets/{ticket}/assign`<br>`POST /api/v1/admin/tickets/{ticket}/close`<br>`POST /api/v1/admin/tickets/{ticket}/messages/{message}/attachments`<br>`GET /api/v1/admin/tickets/{ticket}/attachments/{attachment}`|
|内容|`GET/POST /api/v1/admin/announcements`<br>`POST /api/v1/admin/announcements/{announcement}/publish`<br>`POST /api/v1/admin/announcements/{announcement}/withdraw`<br>`GET/PUT /api/v1/admin/notification-templates`<br>`GET /api/v1/admin/notifications`|
|站点编辑|`GET /api/v1/site`<br>`PUT /api/v1/admin/site`|
|角色|`GET/POST /api/v1/admin/roles`<br>`POST /api/v1/admin/roles/assign`<br>`GET /api/v1/admin/admins`|
|运维|`GET /health/live`<br>`GET /health/ready`<br>`GET /api/v1/admin/audit`<br>`GET /api/v1/admin/reports/overview`|
|非浏览器|`GET /metrics`<br>`POST /api/v1/payments/callback/{channel}`<br>`POST /api/v1/node/heartbeat`<br>`GET /api/v1/node/users`<br>`GET /api/v1/node/routing`<br>`POST /api/v1/node/routing/receipts`<br>`POST /api/v1/node/traffic`|

非浏览器接口由运维系统、支付回调方或节点调用。浏览器不持有这些凭证。订阅客户端组中只有 imports 由工作区直接请求，其他两项由客户端使用。CSV、附件、配置文件直接返回文件体。其他接口使用统一 JSON。

支付以服务端确认的订单状态为准。余额付款、充值、创建订单和推广资金操作遵从各接口的幂等键要求。管理写入还须按接口提交新的动态码。权限与资料变更记录见 [身份接入](identity.md)。
