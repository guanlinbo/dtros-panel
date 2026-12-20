# 优惠券、邀请返佣与提现接入

Phase 7 交付优惠券、邀请码、佣金冻结结算与冲正，以及由管理端开关控制的佣金提现。设计依据见 [决策 0007](decisions/0007-affiliate.md)。金额均为币种最小单位的十进制字符串，比例为基点。

## 优惠券

管理端需要 affiliate.manage 权限，写操作带 otp 并写审计。

|操作|路径|说明|
|---|---|---|
|新建|POST /admin/coupons|code 为大写字母、数字、下划线、连字符，4 至 32 位。kind 为 fixed 或 percent，percent 的 value 为基点，最大 10000。可选 plan_id、user_id、new_only、total_limit，必填 user_limit、starts_at、ends_at|
|列表|GET /admin/coupons|含 taken，即占用中与已使用次数|
|停用|POST /admin/coupons/{coupon}/disable|已占用的订单仍可完成支付|

用户下单 POST /orders 时可带 coupon 字段，大小写不敏感。返回的 discount 为折扣，amount 为应付金额。不适用的券一律返回 409，不区分券码不存在、过期、次数用尽或条件不符。规则：

- 有效期左闭右开，门槛 minimum 按原价比较，固定金额券币种须与套餐一致。
- 百分比向下取整。折扣封顶到原价减 1，应付至少 1 个最小单位。
- new_only 要求用户没有任何已付款的非充值订单。
- 次数按占用中和已使用计算。订单取消、过期或失败时自动释放，订单完成时确认使用，退款不退还次数。
- 同一幂等键换券或去掉券码返回 409。

## 邀请与佣金

|操作|路径|说明|
|---|---|---|
|生成邀请码|POST /invites|每人最多 20 个，返佣基点取生成时的配置|
|邀请码列表|GET /invites|含已邀请人数|
|调整基点|PATCH /admin/invites/{invite}|first_bps、renew_bps、otp，只影响之后的订单|
|推广概况|GET /affiliate|withdrawal 表示当前是否允许提现，balances 按币种给出 commission（可用佣金）和 frozen（冻结中）|
|佣金记录|GET /affiliate/commissions|rate_bps、amount、release_at、state|
|转入钱包|POST /affiliate/transfers|Idempotency-Key 请求头，amount、currency|

被邀请人用邀请码注册后，其每笔非充值订单完成时按实付金额计佣。第一笔用首单基点，之后用续费基点，向下取整，为 0 时不记录。佣金先冻结 DTROS_COMMISSION_HOLD_HOURS 小时，Worker 每分钟把到期佣金转入可用佣金。退款时冻结中的佣金直接冲正，已结算的佣金从可用佣金扣回，余额不足时退款返回 409，需要人工处理。可用佣金随时可以转入钱包购买套餐，转入后与充值余额一样不可提现。

## 佣金提现

是否允许提现由管理员通过 PUT /admin/affiliate/settings 提交 withdrawal 和 otp 设置，缺省关闭。关闭时 POST /affiliate/withdrawals 返回 403，已提交的申请仍可审核完结，同一幂等键的重放仍返回原申请。

|操作|路径|说明|
|---|---|---|
|申请|POST /affiliate/withdrawals|Idempotency-Key 请求头，amount、currency、destination（收款信息，最长 256 字符）。同时最多一笔待处理，否则 409|
|本人记录|GET /affiliate/withdrawals|不返回收款信息|
|待审列表|GET /admin/withdrawals?state=pending|不返回收款信息|
|详情|GET /admin/withdrawals/{withdrawal}|返回解密后的收款信息|
|审核|POST /admin/withdrawals/{withdrawal}/review|action 为 approve、reject 或 pay，note 最长 200 字符，otp|

pending 可批准或驳回，approved 可标记已打款或驳回，其他转换返回 409。申请时佣金转入冻结，驳回退回可用佣金。面板不执行转账，pay 只记录管理员已在外部完成打款。收款信息加密存储，不写日志。

## 尚未完成

- 真实打款渠道和对账、提现手续费、单日限额与最低金额。
- 已结算佣金不足以扣回时的人工调账工具。
- 优惠券批量生成、按用户查询券和推广报表在 Phase 9 统计中补齐。
