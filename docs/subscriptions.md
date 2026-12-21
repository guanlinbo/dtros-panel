# 套餐与订阅接入

所有路径以 /api/v1 为前缀，字段和返回类型以 [OpenAPI](../api/openapi.yaml) 为准，设计依据见 [决策 0004](decisions/0004-subscriptions.md)。金额是币种最小单位整数，流量为 Byte，二者及 rate_bps 在 JSON 中以十进制字符串传输，避免客户端精度丢失。时间均为数据库 UTC，区间左闭右开。

## 管理端

需要管理员令牌和 plans.manage 权限。写操作要求当前 TOTP 动态码 otp，每次写入审计。owner 角色由迁移授予该权限。

|操作|请求|
|---|---|
|节点组|GET /admin/node-groups，POST /admin/node-groups 提交 name。成员维护见 [节点接入](nodes.md)|
|发布套餐|POST /admin/plans。新建时省略 plan_id 和 expected_revision。发布新版本时传 plan_id 和当前修订号 expected_revision，不一致返回 409|
|上下架|PATCH /admin/plans/{plan} 提交 public、sort_weight 和可选 stock。stock 省略或 null 表示不限，0 表示售罄。不产生新版本|
|目录与历史|GET /admin/plans 列出全部套餐最新版本。GET /admin/plans/{plan}/versions 列出该套餐全部版本|

发布请求包含 name、description、period、period_count、price、currency、quota_bytes、device_limit、rate_bps、renewable、upgradable、reset_rule、tier 和 group_ids。

|period|period_count|其他约束|
|---|---|---|
|month|1–120|按起始日锚定，短月取月末，下一期仍按原始日期|
|day|1–3650|按 24 小时日历日累加|
|trial|1–3650|price 必须为 0，不可续费。每人每套餐只领一次|
|unlimited|0|不过期，不可续费，reset_rule 为 none|
|pack|0|流量包，不可续费或换档，不绑定节点组，只能加到已有订阅|

版本发布后不可修改，节点组只能在发布事务内写入，已售版本无法追加节点组。新增节点权限须发布新版本，已有订阅保留原版本权益。

## 用户端

|操作|请求|
|---|---|
|公开目录|GET /plans，无需登录，只展示上架套餐的最新版本|
|领取试用|POST /subscriptions/trial 提交 version_id。重复请求返回原订阅 ID，并发请求按用户串行|
|订阅列表与详情|GET /subscriptions，GET /subscriptions/{id}。返回当期 quota_bytes、bonus_bytes、used_bytes 与 remaining_bytes。到期但 Worker 尚未落库的订阅显示为 expired|
|状态|POST /subscriptions/{id}/state，action 为 pause、resume、auto_on、auto_off 或 revoke。暂停不顺延到期时间，revoke 为终态并撤销密钥|
|自动续费|auto_on 只对可续费版本的 active 订阅生效。Worker 在到期前 24 小时内按当前版本价格从钱包余额续费（同手动续费路径，一个事务内下单、扣款、顺延），同一到期周期最多 3 次、间隔至少 8 小时；余额不足或版本不可续费时记录原因并发 subscription.renew_failed 站内信（同一原因只发一次），成功发 subscription.renewed。GET /subscriptions/{id}/renewal 返回最近一次尝试。见决策 0015|
|订阅密钥|POST /subscriptions/{id}/key，rotate 为 true 时撤销旧密钥并返回新密钥，明文只返回这一次。false 只撤销|
|设备|GET /subscriptions/{id}/history?kind=devices，POST /subscriptions/{id}/devices/revoke 提交 device_id|
|历史|GET /subscriptions/{id}/history，kind 为 events、devices 或 access|
|付费意图|POST /orders，请求头 Idempotency-Key（8–128 个可见 ASCII 字符），正文 kind、version_id，非 purchase 另传 subscription_id，可选 coupon 券码，见 [优惠券](promotion.md)|

访问他人订阅一律返回 404。付费意图返回 pending 订单，15 分钟内未开始支付则由 Worker 置为 expired。相同用户和幂等键重放返回原订单，正文不同返回 409。

|kind|条件|
|---|---|
|purchase|目标版本为当前上架的最新修订且有库存|
|renew|与订阅当前版本相同、可续费，订阅为 active 或 expired。目录下架不影响续费。未过期时从原到期时刻顺延，过期后重新起算|
|pack|目标为流量包，订阅 active 且未到期。增加当期 bonus_bytes，下个周期不结转|
|upgrade / downgrade|分别要求目标 tier 更高或更低，升级还要求原版本 upgradable。按新版本全周期计价并重新起算，不折抵剩余时间。已绑定设备数超过新上限时返回 409|

支付、钱包和退款见 [支付接入](billing.md)。履约入口 subscription.ApplyPaid 只接受 paid 且有金额、币种一致的成功支付的订单，按订单唯一履约，重复调用返回同一订阅。库存在开始支付时预留，履约不再扣减。

## 订阅拉取

```sh
curl http://127.0.0.1:8080/api/v1/subscription/feed?format=json \
  -H 'X-Subscription-Key: <签发时返回的 43 字符密钥>' \
  -H 'X-Device-ID: <客户端生成的 16–128 个可见 ASCII 字符>'
```

拉取不使用登录令牌。订阅须为 active、未到期、有剩余流量，账户须为正常状态。新设备在达到 device_limit 后被拒绝，已撤销的设备不能再次绑定。成功和被拒的拉取都写入访问历史。未知密钥、过期、暂停、撤销和设备超限统一返回 401，不区分原因。

format 支持 json 与 text，结果位于统一 JSON 包装的 data 字段，只包含已授权且在线的节点。自 0.6.0 起 json 的 data 为对象：credential 是由订阅密钥派生的代理凭证，与节点用户列表一致，nodes 为节点名称、地区和端点列表。text 仍为每行一个端点，不含凭证。客户端专用地址另见下文。设备标识是客户端声明值，不能证明硬件身份。

## Worker

Worker 每分钟执行一次 sweep_subscriptions：先为到期窗口内开启自动续费的订阅从余额续费（每轮最多 20 个），再过期待支付订单、落库到期订阅并写入 deadline 事件、为已到期的流量周期补建当前窗口。停机多个月后也只补建当前窗口。访问判断按数据库当前时间计算，不依赖该任务准时运行。

## 一键导入订阅

1. 节点上报协议端点后（一键安装自动完成，见 [节点](nodes.md)），每个节点按 VLESS+REALITY、Hysteria2、AnyTLS、Trojan 顺序导出，选择组默认选中首个 REALITY。Clash（mihomo）与 sing-box 输出全部四种，Surge 只输出 Trojan（其余协议字段未经官方手册确认）。links 格式为 Base64 编码的分享链接列表（vless://、hysteria2://、anytls://、trojan://），供 v2rayN、Shadowrocket、Hiddify 等按订阅地址添加，参数依据 Xray-core 讨论 #716、Hysteria2 URI Scheme、anytls-go uri_scheme 与 trojan-go URL 草案；页面对该格式只复制地址，不调用未经确认的 URL Scheme。证书均由公共 CA 签发，配置不含跳过校验或指纹。节点未上报端点时，沿用「节点管理」登记的 `trojan://host.example:443` 端点。节点必须归属套餐授权组且心跳在线。
2. 在「我的订阅」打开有效订阅，首次生成凭证。点击客户端名称，按客户端提示确认。也可以选择格式后复制订阅地址或显示二维码。未安装客户端时使用手动添加。仅支持已配置的节点，空列表返回 503。开发回环地址只能在同一主机上使用，跨设备导入需要客户端可访问的 HTTPS 域名。
3. 浏览器以 Bearer 请求 GET /subscriptions/{subscription}/imports，带 X-Device-ID 小写标准 UUID。返回可用节点数及加密凭据。GET /subscription/import/{format}/{token} 直接返回客户端配置。支持 clash、sing-box、surge，分别生成 YAML、JSON 和配置文本。sing-box 配置使用本机 127.0.0.1:2080 混合入站。URL Scheme 参考 [Clash Verge Rev](https://www.clashverge.dev/guide/url_schemes.html)、[sing-box](https://sing-box.sagernet.org/clients/general/) 与 [Surge](https://manual.nssurge.com/tools/url-scheme.html)。
4. 每次下载沿用原有订阅权限校验。导入地址绑定签发时的设备标识，同一地址在多台设备上仍被视作一个标识。设备管理可撤销该授权。重置或撤销订阅密钥会使全部旧地址失效。地址、二维码和下载文件都是敏感信息，不能分享、记录原始请求路径或提交到版本库。密钥环轮换时需保留解密旧凭据的密钥。
