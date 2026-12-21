# 钱包与支付接入

所有路径以 /api/v1 为前缀，字段以 [OpenAPI](../api/openapi.yaml) 为准，设计依据见 [决策 0005](decisions/0005-billing.md)。金额为币种最小单位整数，JSON 中以十进制字符串传输，钱包流水的扣减为负数。当前只有内置余额渠道和开发用 Mock 渠道，未接入任何真实收款渠道。

## 用户端

|操作|请求|
|---|---|
|钱包|GET /wallet 返回各币种可用余额，GET /wallet/entries 返回分录流水|
|充值|POST /wallet/deposits，请求头 Idempotency-Key，正文 amount、currency。单笔 1 至 DTROS_MAX_DEPOSIT（默认 1000000000）|
|订单|GET /orders、GET /orders/{order}。套餐订单仍由 POST /orders 创建，见 [套餐与订阅](subscriptions.md)|
|可用渠道|GET /payment-channels，只列出已启用的外部渠道|
|余额支付|POST /orders/{order}/pay-balance，无正文。返回 subscription_id|
|外部支付|POST /orders/{order}/payments 提交 channel_id，返回 external_id、金额、手续费和截止时间。重复调用返回同一记录，换渠道返回 409|
|取消|POST /orders/{order}/cancel，无正文，仅限 pending 或 paying|

余额支付只接受未过期的 pending 套餐订单，在一个事务内预留库存、扣款并履约。余额不足、库存售罄或订阅状态不符返回 409，订单保持 pending，余额和库存不变。充值订单不能用余额支付。

外部支付把订单置为 paying，预留有限库存，并把截止时间延长到 DTROS_PAY_WINDOW_MINUTES（默认 30）分钟后。到账后资金先进入钱包，再自动扣款履约。以下情况资金留在钱包，可用于其他订单：

- 订单在到账前被取消，或因超时被 Worker 置为 expired。
- 支付先报失败、订单已转 failed，渠道之后又报成功。
- 履约时发现订阅已撤销、账户被封禁等冲突，订单转 failed。

## Mock 渠道回调

开发环境在 DTROS_PAYMENT_SECRETS 中配置密钥，例如 `mock=$(openssl rand -hex 32)`，再由管理员创建并启用渠道。渠道方向 POST /payments/callback/{channel} 发送如下报文。

```json
{"event_id":"evt-1","external_id":"mock_...","state":"succeeded","amount":"1200","currency":"USD"}
```

请求头 X-DTROS-Timestamp 为 Unix 秒，X-DTROS-Signature 为小写十六进制 HMAC-SHA256(密钥, 时间戳 + "." + 原始报文)。可用以下命令模拟渠道方，密钥只在本机环境变量中出现。

```sh
body='{"event_id":"evt-1","external_id":"mock_...","state":"succeeded","amount":"1200","currency":"USD"}'
ts=$(date +%s)
sig=$(printf '%s.%s' "$ts" "$body" | openssl dgst -sha256 -mac HMAC -macopt hexkey:"$MOCK_KEY" -hex | sed 's/^.* //')
curl -i http://127.0.0.1:8080/api/v1/payments/callback/<channel> -H 'Content-Type: application/json' \
  -H "X-DTROS-Timestamp: $ts" -H "X-DTROS-Signature: $sig" --data "$body"
```

|结果|含义|
|---|---|
|200|已处理，或同一事件的重复投递|
|401|签名错误或时间戳超出 5 分钟|
|404|渠道不存在、已停用、非 Mock，或支付流水不存在|
|409|同一 event_id 的报文与首次不同|
|400|签名正确但报文字段不合法|

金额或币种与支付记录不符，或已成功的支付又报失败时，回调返回 200 并写入对账差异，不入账。

## 管理端

需要 billing.manage 权限，写操作要求 otp 并写入审计。

|操作|请求|
|---|---|
|渠道|GET /admin/payment-channels。POST 提交 name、secret_ref、fee_bps 新建停用的 Mock 渠道，secret_ref 必须已在配置中。PATCH /admin/payment-channels/{channel} 提交 enabled。内置 balance 渠道不可修改|
|退款|POST /admin/orders/{order}/refund 提交 revoke。仅限已完成的套餐订单，全额退回用户钱包，并用新凭证冲正原消费。revoke 为 true 时同时撤销该订单履约的订阅。同一事务内冲正该订单的邀请佣金，已结算佣金不足以扣回时返回 409|
|对账|GET /admin/reconciliations，status=open 只看未处理。POST /admin/reconciliations/{id}/resolve 标记已处理，重复标记返回 409|

退款不会改变续费、换档或流量包已经生效的权益，管理员需要通过 revoke 决定是否撤销订阅。原路退回外部渠道和手续费入账尚未实现。佣金提现见 [优惠券与推广](promotion.md)。

## Worker

sweep_subscriptions 每分钟把超时的 paying 订单置为 expired 并释放预留库存。对应的支付记录保持 pending，迟到的成功回调仍会入钱包。

## 前端退款进度

本人创建 refund 分类工单时可以携带 refund_order_id。仅已完成的非充值订单允许关联。一个订单可保留多个历史申请，同时只允许一个未关闭申请。GET /orders/{order}/summary 返回本人订单关联的工单 ID、时间和状态，以及最近一笔支付的 external_id。历史无关联工单不自动归单。关闭工单不触发退款，退款仍由具备权限的管理员通过原退款流程确认，并以订单状态和账本为准。
