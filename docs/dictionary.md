# 数据字典

每表默认含 id UUID 主键（uuidv7）和 created_at TIMESTAMPTZ NOT NULL DEFAULT now()。traffic_usage 的主键另含 measured_at。下表列出其余全部字段，NOT NULL 为必填。系统表由 Goose、River 分别维护。金额均为最小单位，时间为 UTC，流量为字节。

## 身份与权限

### users · 用户账户

字段 | 定义 | 说明
---|---|---
`email` | `TEXT NOT NULL UNIQUE` | 规范邮箱
`password_hash` | `TEXT` | Argon2id编码
`status` | `TEXT NOT NULL CHECK (status IN ('pending', 'active', 'banned', 'closed'))` | 账户状态
`display_name` | `TEXT` | 昵称
`verified_at` | `TIMESTAMPTZ` | 邮箱验证
`closed_at` | `TIMESTAMPTZ` | 注销

```sql
CHECK (email = lower(btrim(email)) AND email <> '')
CREATE INDEX ON users (status, id);
```

### admins · 独立管理员

字段 | 定义 | 说明
---|---|---
`email` | `TEXT NOT NULL UNIQUE` | 规范邮箱
`password_hash` | `TEXT NOT NULL` | 密码摘要
`totp_secret` | `BYTEA NOT NULL` | 加密二次验证密钥
`enabled` | `BOOLEAN NOT NULL DEFAULT true` | 启用

```sql
CHECK (email = lower(btrim(email)) AND email <> '')
```

### roles · 管理角色

字段 | 定义 | 说明
---|---|---
`name` | `TEXT NOT NULL UNIQUE` | 角色名称

### permissions · 细粒度权限

字段 | 定义 | 说明
---|---|---
`code` | `TEXT NOT NULL UNIQUE` | 操作标识

### admin_roles · 角色授予

字段 | 定义 | 说明
---|---|---
`admin_id` | `UUID NOT NULL REFERENCES admins(id)` | 管理员
`role_id` | `UUID NOT NULL REFERENCES roles(id)` | 角色

```sql
UNIQUE (admin_id, role_id)
```

### role_permissions · 角色许可

字段 | 定义 | 说明
---|---|---
`role_id` | `UUID NOT NULL REFERENCES roles(id)` | 角色
`permission_id` | `UUID NOT NULL REFERENCES permissions(id)` | 权限

```sql
UNIQUE (role_id, permission_id)
```

### identities · 外部登录与通行密钥

字段 | 定义 | 说明
---|---|---
`user_id` | `UUID NOT NULL REFERENCES users(id)` | 所有人
`provider` | `TEXT NOT NULL CHECK (provider IN ('google', 'passkey'))` | 提供者
`subject` | `TEXT NOT NULL` | 外部标识或凭证ID
`public_key` | `BYTEA` | 通行公钥
`sign_count` | `BIGINT NOT NULL DEFAULT 0 CHECK (sign_count >= 0)` | 签名计数

```sql
UNIQUE (provider, subject)
CHECK (provider <> 'passkey' OR public_key IS NOT NULL)
```

### auth_factors · 双因素和恢复码

字段 | 定义 | 说明
---|---|---
`user_id` | `UUID NOT NULL REFERENCES users(id)` | 所有人
`kind` | `TEXT NOT NULL CHECK (kind IN ('totp', 'recovery'))` | 类型
`material` | `BYTEA NOT NULL` | 加密密钥或单次码摘要
`used_at` | `TIMESTAMPTZ` | 已用时间

### sessions · 登录设备与会话

字段 | 定义 | 说明
---|---|---
`user_id` | `UUID REFERENCES users(id)` | 用户
`admin_id` | `UUID REFERENCES admins(id)` | 管理员
`device_label` | `TEXT NOT NULL` | 设备名
`expires_at` | `TIMESTAMPTZ NOT NULL` | 截止
`revoked_at` | `TIMESTAMPTZ` | 撤销

```sql
CHECK (num_nonnulls(user_id, admin_id) = 1)
CREATE INDEX ON sessions (user_id, id);
```

### refresh_tokens · 轮换链

字段 | 定义 | 说明
---|---|---
`session_id` | `UUID NOT NULL REFERENCES sessions(id)` | 会话
`digest` | `BYTEA NOT NULL UNIQUE` | 令牌摘要
`parent_id` | `UUID UNIQUE REFERENCES refresh_tokens(id)` | 上一代
`expires_at` | `TIMESTAMPTZ NOT NULL` | 截止
`consumed_at` | `TIMESTAMPTZ` | 已轮换

```sql
CREATE INDEX ON refresh_tokens (session_id);
```

### email_challenges · 邮件验证

字段 | 定义 | 说明
---|---|---
`email` | `TEXT NOT NULL` | 目标邮箱
`purpose` | `TEXT NOT NULL CHECK (purpose IN ('register', 'reset', 'change'))` | 用途
`digest` | `BYTEA NOT NULL` | 带密钥摘要
`attempts` | `BIGINT NOT NULL DEFAULT 0 CHECK (attempts >= 0)` | 尝试次数
`expires_at` | `TIMESTAMPTZ NOT NULL` | 截止
`consumed_at` | `TIMESTAMPTZ` | 已用

```sql
CREATE INDEX ON email_challenges (email, purpose, id);
CREATE INDEX ON email_challenges (expires_at);
```

### login_events · 登录历史

字段 | 定义 | 说明
---|---|---
`user_id` | `UUID REFERENCES users(id)` | 用户
`admin_id` | `UUID REFERENCES admins(id)` | 管理员
`source` | `inet NOT NULL` | 客户端地址
`success` | `BOOLEAN NOT NULL` | 成功

```sql
CHECK (num_nonnulls(user_id, admin_id) <= 1)
CREATE INDEX ON login_events (user_id, id);
```

### audit_events · 操作审计

字段 | 定义 | 说明
---|---|---
`admin_id` | `UUID REFERENCES admins(id)` | 操作者
`action` | `TEXT NOT NULL` | 操作
`target` | `TEXT NOT NULL` | 资源标识
`request_id` | `TEXT NOT NULL` | 请求号
`details` | `JSONB NOT NULL` | 脱敏变更摘要

```sql
CREATE INDEX ON audit_events (admin_id, id);
```

### settings · 系统设置

字段 | 定义 | 说明
---|---|---
`key` | `TEXT NOT NULL UNIQUE` | 配置项
`value` | `JSONB NOT NULL` | 非敏感参数
`revision` | `BIGINT NOT NULL CHECK (revision > 0)` | 乐观版本

## 套餐订阅与节点

### node_groups · 节点组

字段 | 定义 | 说明
---|---|---
`name` | `TEXT NOT NULL UNIQUE` | 组名

### nodes · 节点

字段 | 定义 | 说明
---|---|---
`name` | `TEXT NOT NULL UNIQUE` | 节点名
`region` | `TEXT NOT NULL CHECK (region ~ '^[A-Z]{2}$')` | 所在地区
`tags` | `text[] NOT NULL` | 标签集合
`endpoint` | `TEXT NOT NULL` | 连接地址
`api_version` | `BIGINT NOT NULL CHECK (api_version > 0)` | 协议版本
`status` | `TEXT NOT NULL CHECK (status IN ('offline', 'online', 'maintenance'))` | 状态
`multiplier_bps` | `BIGINT NOT NULL DEFAULT 10000 CHECK (multiplier_bps >= 0)` | 计费倍率基点
`last_seen_at` | `TIMESTAMPTZ` | 最后心跳

```sql
CREATE INDEX ON nodes (status, last_seen_at);
```

### node_members · 节点归组

字段 | 定义 | 说明
---|---|---
`node_id` | `UUID NOT NULL REFERENCES nodes(id)` | 节点
`group_id` | `UUID NOT NULL REFERENCES node_groups(id)` | 组

```sql
UNIQUE (node_id, group_id)
```

### node_credentials · 节点鉴权

字段 | 定义 | 说明
---|---|---
`node_id` | `UUID NOT NULL REFERENCES nodes(id)` | 节点
`digest` | `BYTEA NOT NULL UNIQUE` | 凭证摘要
`expires_at` | `TIMESTAMPTZ NOT NULL` | 有效期
`revoked_at` | `TIMESTAMPTZ` | 撤销

### node_endpoints · 节点协议端点

节点自报的对外端点，每个协议一行，只含客户端所需的公开参数。证书一律由公共 CA 签发，不存指纹，客户端按 SNI 正常校验。节点每次上报整体替换本节点全部行。REALITY 私钥、证书私钥和代理凭证不入库。

字段 | 定义 | 说明
---|---|---
`node_id` | `UUID NOT NULL REFERENCES nodes(id)` | 节点，与 protocol 组成主键
`protocol` | `TEXT NOT NULL CHECK (protocol IN ('vless_reality', 'hysteria2', 'anytls', 'trojan'))` | 协议
`host` | `TEXT NOT NULL CHECK (host ~ '^[A-Za-z0-9.:-]{1,253}$')` | 客户端连接地址，节点未声明时取上报来源公网地址
`port` | `INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535)` | 端口，Hysteria2 为 UDP
`server_name` | `TEXT NOT NULL CHECK (server_name ~ '^[A-Za-z0-9.:-]{1,253}$')` | 客户端 SNI，节点域名
`reality_public_key` | `TEXT CHECK (reality_public_key ~ '^[A-Za-z0-9_-]{43}$')` | X25519 公钥，base64url 无填充，仅 vless_reality
`reality_short_id` | `TEXT CHECK (reality_short_id ~ '^([0-9a-f]{2}){0,8}$')` | short_id，仅 vless_reality
`flow` | `TEXT NOT NULL DEFAULT '' CHECK (flow IN ('', 'xtls-rprx-vision'))` | VLESS 流控
`obfs_password` | `TEXT NOT NULL DEFAULT '' CHECK (length(obfs_password) <= 128)` | Hysteria2 salamander 混淆密码，下发给所有订阅者
`reported_at` | `TIMESTAMPTZ NOT NULL DEFAULT now()` | 上报时间

```sql
PRIMARY KEY (node_id, protocol)
CONSTRAINT endpoint_reality CHECK ((protocol = 'vless_reality') = (reality_public_key IS NOT NULL AND reality_short_id IS NOT NULL))
CONSTRAINT endpoint_flow CHECK (flow = '' OR protocol = 'vless_reality')
CONSTRAINT endpoint_obfs CHECK (obfs_password = '' OR protocol = 'hysteria2')
```

### node_samples · 节点负载采样

字段 | 定义 | 说明
---|---|---
`node_id` | `UUID NOT NULL REFERENCES nodes(id)` | 节点
`load_bps` | `INTEGER NOT NULL CHECK (load_bps BETWEEN 0 AND 10000)` | 负载基点
`connections` | `BIGINT NOT NULL CHECK (connections >= 0)` | 活跃连接

```sql
CREATE INDEX ON node_samples (node_id, created_at);
```

### plans · 套餐目录

字段 | 定义 | 说明
---|---|---
`name` | `TEXT NOT NULL` | 名称
`public` | `BOOLEAN NOT NULL DEFAULT false` | 公开销售
`sort_weight` | `BIGINT NOT NULL DEFAULT 0` | 排序
`stock` | `BIGINT CHECK (stock >= 0)` | 剩余库存空为不限

### plan_versions · 套餐权益快照

字段 | 定义 | 说明
---|---|---
`plan_id` | `UUID NOT NULL REFERENCES plans(id)` | 套餐
`revision` | `BIGINT NOT NULL CHECK (revision > 0)` | 版本
`description` | `TEXT NOT NULL` | 说明
`period` | `TEXT NOT NULL CHECK (period IN ('month', 'day', 'unlimited', 'pack', 'trial'))` | 周期单位
`period_count` | `BIGINT NOT NULL CHECK (period_count >= 0)` | 周期数量
`price` | `BIGINT NOT NULL CHECK (price >= 0)` | 原价
`currency` | `TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$')` | 币种
`quota_bytes` | `BIGINT NOT NULL CHECK (quota_bytes >= 0)` | 配额
`device_limit` | `BIGINT NOT NULL CHECK (device_limit > 0)` | 设备上限
`rate_bps` | `BIGINT NOT NULL CHECK (rate_bps >= 0)` | 速率bit每秒零不限
`renewable` | `BOOLEAN NOT NULL` | 允许续费
`upgradable` | `BOOLEAN NOT NULL` | 允许升级
`reset_rule` | `TEXT NOT NULL CHECK (reset_rule IN ('none', 'calendar_month', 'anniversary'))` | 重置

```sql
UNIQUE (plan_id, revision)
CHECK ((period IN ('unlimited','pack')) = (period_count = 0))
CHECK (period <> 'trial' OR price = 0)
```

### plan_groups · 套餐节点许可

字段 | 定义 | 说明
---|---|---
`version_id` | `UUID NOT NULL REFERENCES plan_versions(id)` | 版本
`group_id` | `UUID NOT NULL REFERENCES node_groups(id)` | 节点组

```sql
UNIQUE (version_id, group_id)
```

### subscriptions · 独立订阅

字段 | 定义 | 说明
---|---|---
`user_id` | `UUID NOT NULL REFERENCES users(id)` | 订户
`version_id` | `UUID NOT NULL REFERENCES plan_versions(id)` | 当前权益
`state` | `TEXT NOT NULL CHECK (state IN ('pending', 'active', 'paused', 'expired', 'revoked'))` | 状态
`starts_at` | `TIMESTAMPTZ NOT NULL` | 起始
`expires_at` | `TIMESTAMPTZ` | 截止空为不限
`auto_renew` | `BOOLEAN NOT NULL DEFAULT false` | 自动续费

```sql
UNIQUE (id, user_id)
CHECK (expires_at IS NULL OR expires_at > starts_at)
CREATE INDEX ON subscriptions (user_id, id);
CREATE INDEX ON subscriptions (expires_at) WHERE state = 'active';
```

### subscription_events · 订阅变更

字段 | 定义 | 说明
---|---|---
`subscription_id` | `UUID NOT NULL REFERENCES subscriptions(id)` | 订阅
`version_id` | `UUID NOT NULL REFERENCES plan_versions(id)` | 权益快照
`state` | `TEXT NOT NULL CHECK (state IN ('pending', 'active', 'paused', 'expired', 'revoked'))` | 新状态
`reason` | `TEXT NOT NULL` | 原因

```sql
CREATE INDEX ON subscription_events (subscription_id, id);
```

### subscription_keys · 订阅凭证

字段 | 定义 | 说明
---|---|---
`subscription_id` | `UUID NOT NULL REFERENCES subscriptions(id)` | 订阅
`digest` | `BYTEA NOT NULL UNIQUE` | 凭证摘要
`revoked_at` | `TIMESTAMPTZ` | 撤销

```sql
CREATE UNIQUE INDEX ON subscription_keys (subscription_id) WHERE revoked_at IS NULL;
```

### devices · 订阅设备

字段 | 定义 | 说明
---|---|---
`device_label` | `TEXT NOT NULL DEFAULT ''` | 自定义名称，最多 100 字节，空串表示未命名（017）
`subscription_id` | `UUID NOT NULL REFERENCES subscriptions(id)` | 订阅
`fingerprint` | `BYTEA NOT NULL` | 设备摘要
`last_seen_at` | `TIMESTAMPTZ NOT NULL` | 最近访问
`revoked_at` | `TIMESTAMPTZ` | 移除

```sql
UNIQUE (subscription_id, fingerprint)
```

### subscription_access · 订阅访问

字段 | 定义 | 说明
---|---|---
`key_id` | `UUID NOT NULL REFERENCES subscription_keys(id)` | 凭证
`device_id` | `UUID REFERENCES devices(id)` | 设备
`format` | `TEXT NOT NULL` | 输出格式
`success` | `BOOLEAN NOT NULL` | 成功

```sql
CREATE INDEX ON subscription_access (key_id, id);
```

## 访问路由

### routing_policies · 作用范围

字段 | 定义 | 说明
---|---|---
`name` | `TEXT NOT NULL UNIQUE` | 策略名
`scope` | `TEXT NOT NULL CHECK (scope IN ('global', 'group', 'node', 'plan', 'subscription'))` | 范围
`group_id` | `UUID REFERENCES node_groups(id)` | 节点组
`node_id` | `UUID REFERENCES nodes(id)` | 节点
`version_id` | `UUID REFERENCES plan_versions(id)` | 套餐版本
`subscription_id` | `UUID REFERENCES subscriptions(id)` | 订阅
`active_revision` | `BIGINT` | 生效版本空为停用

```sql
CHECK ((scope = 'group') = (group_id IS NOT NULL) AND (scope = 'node') = (node_id IS NOT NULL) AND (scope = 'plan') = (version_id IS NOT NULL) AND (scope = 'subscription') = (subscription_id IS NOT NULL))
```

活动版本另有复合外键 (id, active_revision) 引用 routing_versions(policy_id, revision)。

### routing_versions · 路由版本

字段 | 定义 | 说明
---|---|---
`policy_id` | `UUID NOT NULL REFERENCES routing_policies(id)` | 策略
`revision` | `BIGINT NOT NULL CHECK (revision > 0)` | 递增版本
`default_action` | `TEXT NOT NULL CHECK (default_action IN ('allow', 'deny'))` | 默认动作
`published_at` | `TIMESTAMPTZ` | 发布时间
`digest` | `BYTEA` | 内容摘要
`admin_id` | `UUID NOT NULL REFERENCES admins(id)` | 作者

```sql
UNIQUE (policy_id, revision)
CHECK ((published_at IS NULL) = (digest IS NULL) AND octet_length(digest) = 32)
```

### routing_rules · 访问规则

字段 | 定义 | 说明
---|---|---
`routing_version_id` | `UUID NOT NULL REFERENCES routing_versions(id)` | 路由版本
`priority` | `BIGINT NOT NULL CHECK (priority >= 0)` | 优先级
`action` | `TEXT NOT NULL CHECK (action IN ('allow', 'deny'))` | 动作
`kind` | `TEXT NOT NULL CHECK (kind IN ('domain', 'suffix', 'network', 'country'))` | 匹配类型
`domain` | `TEXT` | ASCII主机
`network` | `cidr` | 目标网段
`country` | `TEXT CHECK (country ~ '^[A-Z]{2}$')` | 目标国家地区

```sql
UNIQUE (routing_version_id, priority)
CHECK ((kind IN ('domain','suffix')) = (domain IS NOT NULL) AND (kind = 'network') = (network IS NOT NULL) AND (kind = 'country') = (country IS NOT NULL))
CHECK (length(domain) <= 253 AND domain ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?([.][a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$')
```

### routing_receipts · 节点应用回执

字段 | 定义 | 说明
---|---|---
`node_id` | `UUID NOT NULL REFERENCES nodes(id)` | 节点
`routing_version_id` | `UUID NOT NULL REFERENCES routing_versions(id)` | 路由版本
`state` | `TEXT NOT NULL CHECK (state IN ('applied', 'failed', 'removed'))` | 结果
`digest` | `BYTEA` | 实际指纹
`error_code` | `TEXT` | 原因码

```sql
CHECK (state <> 'applied' OR (digest IS NOT NULL AND octet_length(digest) = 32))
CREATE INDEX ON routing_receipts (node_id, routing_version_id, id);
```

## 订单与结算

### coupons · 优惠定义

字段 | 定义 | 说明
---|---|---
`code` | `TEXT NOT NULL UNIQUE` | 优惠码
`kind` | `TEXT NOT NULL CHECK (kind IN ('fixed', 'percent'))` | 类型
`value` | `BIGINT NOT NULL CHECK (value > 0)` | 金额或折扣基点
`currency` | `TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$')` | 金额币种
`minimum` | `BIGINT NOT NULL DEFAULT 0 CHECK (minimum >= 0)` | 门槛
`plan_id` | `UUID REFERENCES plans(id)` | 套餐限定
`user_id` | `UUID REFERENCES users(id)` | 用户限定
`new_only` | `BOOLEAN NOT NULL DEFAULT false` | 首单限定
`total_limit` | `BIGINT CHECK (total_limit > 0)` | 总次数
`user_limit` | `BIGINT NOT NULL CHECK (user_limit > 0)` | 单用户次数
`starts_at` | `TIMESTAMPTZ NOT NULL` | 起始
`ends_at` | `TIMESTAMPTZ NOT NULL` | 截止

```sql
CHECK (starts_at < ends_at AND (kind <> 'percent' OR value <= 10000))
```

### orders · 订单价格快照

字段 | 定义 | 说明
---|---|---
`number` | `TEXT NOT NULL UNIQUE` | 订单号
`user_id` | `UUID NOT NULL REFERENCES users(id)` | 购买人
`kind` | `TEXT NOT NULL CHECK (kind IN ('purchase', 'renew', 'upgrade', 'downgrade', 'deposit', 'pack', 'reset'))` | 类型
`state` | `TEXT NOT NULL CHECK (state IN ('pending', 'paying', 'paid', 'fulfilling', 'completed', 'cancelled', 'expired', 'refunding', 'refunded', 'failed'))` | 状态
`version_id` | `UUID REFERENCES plan_versions(id)` | 购买版本
`subscription_id` | `UUID` | 目标订阅
`subtotal` | `BIGINT NOT NULL CHECK (subtotal >= 0)` | 原金额
`discount` | `BIGINT NOT NULL DEFAULT 0 CHECK (discount >= 0)` | 折扣
`amount` | `BIGINT NOT NULL CHECK (amount >= 0)` | 实付金额
`currency` | `TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$')` | 币种
`snapshot` | `JSONB NOT NULL` | 下单时条件
`idempotency_key` | `TEXT NOT NULL` | 请求键
`request_hash` | `BYTEA NOT NULL` | 请求摘要
`expires_at` | `TIMESTAMPTZ NOT NULL` | 支付截止

```sql
UNIQUE (user_id, idempotency_key)
UNIQUE (id, currency)
UNIQUE (id, user_id)
FOREIGN KEY (subscription_id, user_id) REFERENCES subscriptions(id, user_id)
CHECK (amount = subtotal - discount AND expires_at > created_at)
CHECK ((kind = 'deposit') = (version_id IS NULL) AND (kind IN ('purchase','deposit')) = (subscription_id IS NULL))
CREATE INDEX ON orders (expires_at) WHERE state = 'pending';
CREATE INDEX ON orders (user_id, id);
```

### order_events · 订单历史

字段 | 定义 | 说明
---|---|---
`order_id` | `UUID NOT NULL REFERENCES orders(id)` | 订单
`state` | `TEXT NOT NULL` | 新状态
`admin_id` | `UUID REFERENCES admins(id)` | 人工操作人
`reason` | `TEXT NOT NULL` | 原因

```sql
CREATE INDEX ON order_events (order_id, id);
```

### fulfillments · 唯一履约

字段 | 定义 | 说明
---|---|---
`order_id` | `UUID NOT NULL UNIQUE REFERENCES orders(id)` | 订单
`subscription_id` | `UUID REFERENCES subscriptions(id)` | 开通订阅
`details` | `JSONB NOT NULL` | 履约结果

### coupon_uses · 优惠占用

字段 | 定义 | 说明
---|---|---
`coupon_id` | `UUID NOT NULL REFERENCES coupons(id)` | 优惠券
`order_id` | `UUID NOT NULL UNIQUE REFERENCES orders(id)` | 订单
`state` | `TEXT NOT NULL CHECK (state IN ('reserved', 'used', 'released'))` | 占用状态

```sql
CREATE INDEX ON coupon_uses (coupon_id, state);
```

### payment_channels · 支付配置

字段 | 定义 | 说明
---|---|---
`name` | `TEXT NOT NULL UNIQUE` | 实例名
`provider` | `TEXT NOT NULL` | 适配器
`secret_ref` | `TEXT NOT NULL` | 密钥引用
`fee_bps` | `INTEGER NOT NULL CHECK (fee_bps BETWEEN 0 AND 10000)` | 手续费率
`enabled` | `BOOLEAN NOT NULL DEFAULT false` | 启用

### payments · 支付尝试

字段 | 定义 | 说明
---|---|---
`order_id` | `UUID NOT NULL` | 订单
`channel_id` | `UUID NOT NULL REFERENCES payment_channels(id)` | 渠道
`external_id` | `TEXT` | 渠道流水
`amount` | `BIGINT NOT NULL CHECK (amount >= 0)` | 金额
`currency` | `TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$')` | 币种
`fee` | `BIGINT NOT NULL CHECK (fee >= 0)` | 手续费
`state` | `TEXT NOT NULL CHECK (state IN ('pending', 'succeeded', 'failed'))` | 状态

```sql
FOREIGN KEY (order_id, currency) REFERENCES orders(id, currency)
UNIQUE (channel_id, external_id)
CREATE UNIQUE INDEX ON payments (order_id) WHERE state = 'succeeded';
```

### payment_events · 回调收件箱

字段 | 定义 | 说明
---|---|---
`channel_id` | `UUID NOT NULL REFERENCES payment_channels(id)` | 渠道
`event_key` | `TEXT NOT NULL` | 外部事件
`payload_hash` | `BYTEA NOT NULL` | 报文摘要
`processed_at` | `TIMESTAMPTZ` | 完成处理

```sql
UNIQUE (channel_id, event_key)
```

### refunds · 退款

字段 | 定义 | 说明
---|---|---
`payment_id` | `UUID NOT NULL REFERENCES payments(id)` | 支付
`request_key` | `TEXT NOT NULL UNIQUE` | 幂等号
`amount` | `BIGINT NOT NULL CHECK (amount > 0)` | 原币种金额
`state` | `TEXT NOT NULL CHECK (state IN ('pending', 'succeeded', 'failed'))` | 状态

### reconciliations · 对账差异

字段 | 定义 | 说明
---|---|---
`payment_id` | `UUID NOT NULL REFERENCES payments(id)` | 支付
`observed_amount` | `BIGINT NOT NULL CHECK (observed_amount >= 0)` | 外部金额
`observed_state` | `TEXT NOT NULL` | 外部状态
`resolved_at` | `TIMESTAMPTZ` | 解决时间

### ledger_accounts · 分币种科目

字段 | 定义 | 说明
---|---|---
`user_id` | `UUID REFERENCES users(id)` | 所有人空为系统
`kind` | `TEXT NOT NULL CHECK (kind IN ('available', 'frozen', 'clearing', 'revenue', 'commission', 'expense'))` | 科目
`currency` | `TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$')` | 币种

```sql
UNIQUE NULLS NOT DISTINCT (user_id, kind, currency)
UNIQUE (id, currency)
```

### ledger_transactions · 记账凭证

字段 | 定义 | 说明
---|---|---
`posting_xid` | `XID8 NOT NULL DEFAULT pg_current_xact_id()` | 同事务分录校验，触发器强制赋值
`business_key` | `TEXT NOT NULL UNIQUE` | 幂等业务号
`currency` | `TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$')` | 币种
`order_id` | `UUID REFERENCES orders(id)` | 订单
`reversal_of` | `UUID REFERENCES ledger_transactions(id)` | 冲正来源
`reason` | `TEXT NOT NULL` | 业务摘要

```sql
UNIQUE (id, currency)
```

### ledger_entries · 不可变分录

字段 | 定义 | 说明
---|---|---
`transaction_id` | `UUID NOT NULL` | 凭证
`account_id` | `UUID NOT NULL` | 科目
`currency` | `TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$')` | 币种
`amount` | `BIGINT NOT NULL` | 有符号金额

```sql
CHECK (amount <> 0)
FOREIGN KEY (transaction_id, currency) REFERENCES ledger_transactions(id, currency)
FOREIGN KEY (account_id, currency) REFERENCES ledger_accounts(id, currency)
UNIQUE (transaction_id, account_id)
CREATE INDEX ON ledger_entries (account_id, id);
```

## 计量与报表

### traffic_periods · 订阅结算周期

字段 | 定义 | 说明
---|---|---
`subscription_id` | `UUID NOT NULL REFERENCES subscriptions(id)` | 订阅
`starts_at` | `TIMESTAMPTZ NOT NULL` | 周期开始
`ends_at` | `TIMESTAMPTZ` | 周期结束
`quota_bytes` | `BIGINT NOT NULL CHECK (quota_bytes >= 0)` | 初始额度
`bonus_bytes` | `BIGINT NOT NULL DEFAULT 0 CHECK (bonus_bytes >= 0)` | 叠加包
`used_bytes` | `BIGINT NOT NULL DEFAULT 0 CHECK (used_bytes >= 0)` | 已计费

```sql
CHECK (ends_at > starts_at)
UNIQUE (subscription_id, starts_at)
UNIQUE (id, subscription_id)
CREATE UNIQUE INDEX ON traffic_periods (subscription_id) WHERE ends_at IS NULL;
```

### traffic_reports · 计数器去重

字段 | 定义 | 说明
---|---|---
`node_id` | `UUID NOT NULL REFERENCES nodes(id)` | 节点
`subscription_id` | `UUID NOT NULL REFERENCES subscriptions(id)` | 订阅
`epoch` | `UUID NOT NULL` | 重启世代
`sequence` | `BIGINT NOT NULL CHECK (sequence >= 0)` | 批次序号
`measured_at` | `TIMESTAMPTZ NOT NULL` | 采样时刻
`upload_total` | `BIGINT NOT NULL CHECK (upload_total >= 0)` | 上传累计
`download_total` | `BIGINT NOT NULL CHECK (download_total >= 0)` | 下载累计

```sql
UNIQUE (node_id, subscription_id, epoch, sequence)
UNIQUE (id, subscription_id)
```

### traffic_usage · 计费增量

字段 | 定义 | 说明
---|---|---
`report_id` | `UUID NOT NULL` | 上报
`subscription_id` | `UUID NOT NULL REFERENCES subscriptions(id)` | 订阅
`period_id` | `UUID NOT NULL` | 周期
`measured_at` | `TIMESTAMPTZ NOT NULL` | 事件时间分区键
`upload_bytes` | `BIGINT NOT NULL CHECK (upload_bytes >= 0)` | 实际上传
`download_bytes` | `BIGINT NOT NULL CHECK (download_bytes >= 0)` | 实际下载
`multiplier_bps` | `BIGINT NOT NULL CHECK (multiplier_bps >= 0)` | 倍率基点快照
`charged_bytes` | `BIGINT NOT NULL CHECK (charged_bytes >= 0)` | 计费流量

```sql
FOREIGN KEY (report_id, subscription_id) REFERENCES traffic_reports(id, subscription_id)
FOREIGN KEY (period_id, subscription_id) REFERENCES traffic_periods(id, subscription_id)
PRIMARY KEY (measured_at, id)
UNIQUE (measured_at, report_id, period_id)
CREATE INDEX ON traffic_usage (subscription_id, measured_at);
```

### traffic_rollups · 统计汇总

字段 | 定义 | 说明
---|---|---
`subscription_id` | `UUID NOT NULL REFERENCES subscriptions(id)` | 订阅
`node_id` | `UUID NOT NULL REFERENCES nodes(id)` | 节点
`grain` | `TEXT NOT NULL CHECK (grain IN ('hour', 'day', 'month'))` | 粒度
`bucket` | `TIMESTAMPTZ NOT NULL` | 分桶开始
`upload_bytes` | `BIGINT NOT NULL CHECK (upload_bytes >= 0)` | 上传
`download_bytes` | `BIGINT NOT NULL CHECK (download_bytes >= 0)` | 下载
`charged_bytes` | `BIGINT NOT NULL CHECK (charged_bytes >= 0)` | 计费

```sql
UNIQUE (subscription_id, node_id, grain, bucket)
CREATE INDEX ON traffic_rollups (node_id, grain, bucket);
```

## 推广与提现

### invites · 邀请码

字段 | 定义 | 说明
---|---|---
`user_id` | `UUID NOT NULL REFERENCES users(id)` | 邀请人
`code` | `TEXT NOT NULL UNIQUE` | 唯一码
`first_bps` | `INTEGER NOT NULL CHECK (first_bps BETWEEN 0 AND 10000)` | 首单比例
`renew_bps` | `INTEGER NOT NULL CHECK (renew_bps BETWEEN 0 AND 10000)` | 续费比例

```sql
UNIQUE (id, user_id)
```

### referrals · 绑定

字段 | 定义 | 说明
---|---|---
`invite_id` | `UUID NOT NULL` | 邀请码
`inviter_id` | `UUID NOT NULL REFERENCES users(id)` | 邀请人
`invitee_id` | `UUID NOT NULL UNIQUE REFERENCES users(id)` | 受邀人

```sql
FOREIGN KEY (invite_id, inviter_id) REFERENCES invites(id, user_id)
CHECK (inviter_id <> invitee_id)
```

### commissions · 佣金

字段 | 定义 | 说明
---|---|---
`referral_id` | `UUID NOT NULL REFERENCES referrals(id)` | 关系
`order_id` | `UUID NOT NULL UNIQUE REFERENCES orders(id)` | 订单
`rate_bps` | `INTEGER NOT NULL CHECK (rate_bps BETWEEN 0 AND 10000)` | 比例快照
`amount` | `BIGINT NOT NULL CHECK (amount >= 0)` | 原币种佣金
`release_at` | `TIMESTAMPTZ NOT NULL` | 解冻
`state` | `TEXT NOT NULL CHECK (state IN ('frozen', 'settled', 'reversed'))` | 状态

```sql
CREATE INDEX ON commissions (release_at) WHERE state = 'frozen';
```

### withdrawals · 提现申请

字段 | 定义 | 说明
---|---|---
`user_id` | `UUID NOT NULL REFERENCES users(id)` | 提现人
`amount` | `BIGINT NOT NULL CHECK (amount > 0)` | 提现金额
`currency` | `TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$')` | 币种
`state` | `TEXT NOT NULL CHECK (state IN ('pending', 'approved', 'rejected', 'paid'))` | 状态
`reviewer_id` | `UUID REFERENCES admins(id)` | 审核人
`request_key` | `TEXT NOT NULL` | 幂等键

```sql
UNIQUE (user_id, request_key)
```

## 工单与通知

### tickets · 工单

字段 | 定义 | 说明
---|---|---
`refund_order_id` | `UUID REFERENCES orders(id)` | 可空，仅 refund 分类可关联本人订单，未关闭时每单唯一（018）
`user_id` | `UUID NOT NULL REFERENCES users(id)` | 提交者
`assignee_id` | `UUID REFERENCES admins(id)` | 处理人
`category` | `TEXT NOT NULL` | 分类
`subject` | `TEXT NOT NULL` | 主题
`priority` | `TEXT NOT NULL CHECK (priority IN ('low', 'normal', 'high'))` | 优先级
`state` | `TEXT NOT NULL CHECK (state IN ('open', 'waiting', 'closed'))` | 状态

```sql
CREATE INDEX ON tickets (user_id, id);
CREATE INDEX ON tickets (assignee_id, state, id);
```

### ticket_messages · 回复与备注

字段 | 定义 | 说明
---|---|---
`ticket_id` | `UUID NOT NULL REFERENCES tickets(id)` | 工单
`user_id` | `UUID REFERENCES users(id)` | 用户作者
`admin_id` | `UUID REFERENCES admins(id)` | 管理作者
`internal` | `BOOLEAN NOT NULL DEFAULT false` | 内部备注
`body` | `TEXT NOT NULL` | 纯文本

```sql
CHECK (num_nonnulls(user_id, admin_id) = 1 AND (NOT internal OR admin_id IS NOT NULL))
CREATE INDEX ON ticket_messages (ticket_id, id);
```

### attachments · 附件

字段 | 定义 | 说明
---|---|---
`message_id` | `UUID NOT NULL REFERENCES ticket_messages(id)` | 消息
`object_key` | `TEXT NOT NULL UNIQUE` | 存储键
`size_bytes` | `BIGINT NOT NULL CHECK (size_bytes >= 0)` | 大小
`media_type` | `TEXT NOT NULL` | 内容类型

### announcements · 公告

字段 | 定义 | 说明
---|---|---
`admin_id` | `UUID NOT NULL REFERENCES admins(id)` | 作者
`title` | `TEXT NOT NULL` | 标题
`body` | `TEXT NOT NULL` | 正文
`published_at` | `TIMESTAMPTZ` | 发布
`expires_at` | `TIMESTAMPTZ` | 下线

```sql
CHECK (expires_at > published_at)
```

### notification_templates · 多语言模板

字段 | 定义 | 说明
---|---|---
`event` | `TEXT NOT NULL` | 事件
`locale` | `TEXT NOT NULL` | 语言
`channel` | `TEXT NOT NULL CHECK (channel IN ('email', 'telegram', 'webhook', 'inbox'))` | 渠道
`body` | `TEXT NOT NULL` | 模板

```sql
UNIQUE (event, locale, channel)
```

### notifications · 通知记录

字段 | 定义 | 说明
---|---|---
`user_id` | `UUID REFERENCES users(id)` | 收件人
`admin_id` | `UUID REFERENCES admins(id)` | 管理员
`template_id` | `UUID NOT NULL REFERENCES notification_templates(id)` | 模板
`dedup_key` | `TEXT NOT NULL UNIQUE` | 去重键
`payload` | `JSONB NOT NULL` | 渲染参数
`state` | `TEXT NOT NULL CHECK (state IN ('pending', 'sent', 'failed'))` | 状态
`read_at` | `TIMESTAMPTZ` | 已读

```sql
CHECK (num_nonnulls(user_id, admin_id) = 1)
CREATE INDEX ON notifications (user_id, id);
```

### delivery_attempts · 投递历史

字段 | 定义 | 说明
---|---|---
`notification_id` | `UUID NOT NULL REFERENCES notifications(id)` | 通知
`attempt` | `BIGINT NOT NULL CHECK (attempt > 0)` | 次数
`error_code` | `TEXT` | 失败原因

```sql
UNIQUE (notification_id, attempt)
```

## 身份扩展（010）

users、admins 增加 last_totp_step BIGINT NOT NULL DEFAULT -1 记录已接受时间步。email_challenges.user_id UUID 可空，绑定改邮箱或找回账户。sessions 增加管理员索引，auth_factors 每用户只允许一条 TOTP。identities.public_key 对 Passkey 保存完整公开凭证 JSON。

### auth_challenges · 一次性挑战

digest BYTEA UNIQUE 为随机句柄摘要，user_id UUID 可空，purpose TEXT 区分 TOTP、Google 和 Passkey 场景，payload BYTEA 保存密封状态，expires_at TIMESTAMPTZ 为截止时间。除 user_id 外均必填。

### auth_limits · 共享限流

此表无通用列。bucket BYTEA PRIMARY KEY 为按用途派生的来源或账户摘要，hits BIGINT NOT NULL 为次数，expires_at TIMESTAMPTZ NOT NULL 为固定窗口结束时间。

## 套餐与订阅扩展（011）

plan_versions 增加 name TEXT NOT NULL 名称快照、tier INTEGER NOT NULL DEFAULT 0 业务档位（非负）及 publish_xid XID8 NOT NULL 发布事务。数据库在新增时按套餐强制赋值名称和事务号，节点组只允许同事务追加。plans 增加目录索引，devices 增加活跃设备索引，subscriptions 增加到期索引，traffic_periods 增加结束时间索引。

### trial_claims · 试用领取记录

通用 id、created_at 外，user_id UUID NOT NULL、plan_id UUID NOT NULL、subscription_id UUID UNIQUE NOT NULL 分别关联用户、套餐和订阅。复合外键限制订阅归属，(user_id,plan_id) 唯一，领取记录禁止覆盖、清空或删除。

## 支付流程扩展（012）

orders 增加 reserved BOOLEAN NOT NULL DEFAULT false，表示开始支付时已扣减有限库存，释放时据此回补。新增支付中到期索引 paying_orders (expires_at,id) WHERE state='paying' 和用户分页索引 order_page (user_id,id DESC)。payment_channels 增加 known_provider 约束，provider 只允许 balance 和 mock，部分唯一索引保证只有一个 balance 渠道，迁移内置名为 balance 的启用渠道承载余额支付行。payments 增加 order_id 索引，reconciliations 增加未解决差异索引，ledger_transactions 增加 order_id 部分索引。权限表新增 billing.manage 并授予 owner 角色。

## 节点与流量结算扩展（013）

traffic_reports 增加 settled_at TIMESTAMPTZ（为空表示尚未结算，等待缺口补报）和 anomaly BOOLEAN NOT NULL DEFAULT false（计数回退或无所属周期，结算但不计费）。约束 anomaly_settled 要求异常报告必须有 settled_at。新增部分索引 pending_reports (node_id,subscription_id,epoch,sequence) WHERE settled_at IS NULL，节点凭证索引 active_node_credentials (node_id) WHERE revoked_at IS NULL，成员反查索引 group_members (group_id,node_id)，回执索引 version_receipts (routing_version_id,node_id,id)。

函数 ensure_traffic_partitions(ahead INTEGER) RETURNS INTEGER，SECURITY DEFINER，search_path 固定为 public, pg_temp。从当前 UTC 月起预建 ahead+1 个 traffic_usage 月分区，命名 traffic_usage_YYYYMM，返回新建数量。ahead 须在 0 至 24。兜底分区已有目标月份数据时锁父表、建表、迁移数据再挂载。权限表新增 nodes.manage、routing.manage 并授予 owner 角色。本次未新增表或外键，ER 图不变。

## 优惠券、邀请与提现扩展（014）

coupons 增加 disabled_at TIMESTAMPTZ（停用时间，为空表示可用）和约束 coupon_code，code 须匹配 ^[A-Z0-9_-]{4,32}$。新增分页索引 coupon_page (id DESC)、邀请码索引 invite_owner (user_id,id)、推荐反查 referral_inviter (inviter_id,id)、佣金索引 commission_referral (referral_id,id)。

withdrawals 增加 destination BYTEA NOT NULL（AEAD 密封的收款信息，以用户 ID 作关联数据）、reviewed_at TIMESTAMPTZ（首次审核时间）、note TEXT NOT NULL DEFAULT ''（审核备注，最长 200）。约束 reviewed 要求 pending 与 reviewed_at 为空等价。部分唯一索引 open_withdrawal (user_id) WHERE state IN ('pending','approved') 限制每人一笔待处理提现，队列索引 withdrawal_queue (state,id)。

触发器 coupon_state 在 orders.state 变化后执行 sync_coupon_use()：进入 completed 时把该订单 reserved 的 coupon_uses 置为 used，进入 cancelled、expired、failed 时置为 released。settings 表新增使用键 commission.withdrawal，值为 JSON 布尔，缺省视为 false。权限表新增 affiliate.manage 并授予 owner 角色。账本科目沿用 005 定义的 frozen、commission、expense。本次未新增表或外键，ER 图不变。

## 工单、附件、公告与通知扩展（015）

tickets 增加 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()（最后一条消息或状态变化时间）和 closed_at TIMESTAMPTZ。约束 ticket_text 限制 subject 1 至 120 字符、category 1 至 32 字符，ticket_closed 要求 closed 状态与 closed_at 非空等价。新增队列索引 ticket_queue (state,updated_at DESC,id) 和部分索引 open_tickets (user_id) WHERE state<>'closed'，后者支撑每人 10 个未关闭工单的上限。ticket_messages 增加约束 message_body，body 1 至 10000 字符。

attachments 增加 filename TEXT NOT NULL（清理后的文件名，匹配 ^[A-Za-z0-9._-]{1,100}$）和 sha256 BYTEA NOT NULL（内容摘要，32 字节，约束 attachment_digest）。约束 attachment_size 限制 1 至 5242880 字节，attachment_type 限制 media_type 为 PNG、JPEG、GIF、WebP、PDF 和 text/plain。object_key 为存储层随机键，不含用户输入。新增索引 message_attachments (message_id,id)。

announcements 增加 pinned BOOLEAN NOT NULL DEFAULT false 和约束 announcement_text（title 1 至 120、body 1 至 20000 字符），新增部分索引 live_announcements (published_at DESC) WHERE published_at IS NOT NULL。撤回把 expires_at 设为当前时间。

notification_templates 增加 subject TEXT NOT NULL DEFAULT ''（最长 200，email 渠道必填，由应用校验）、updated_at TIMESTAMPTZ NOT NULL DEFAULT now() 和约束 template_text（body 1 至 20000 字符，event 为小写点分名，locale 如 zh-CN）。

notifications 作为投递发件箱，增加 channel TEXT NOT NULL（email、telegram、webhook、inbox，目前应用只写 inbox 和 email）、sent_at TIMESTAMPTZ 和 next_attempt_at TIMESTAMPTZ（pending 外部渠道的下次投递时间）。站内信写入即为 sent，read_at 记录已读。新增部分索引 due_notifications (next_attempt_at,id) WHERE state='pending' AND channel<>'inbox' 和 user_inbox (user_id,id DESC) WHERE channel='inbox'，delivery_attempts 新增 delivery_page (notification_id,attempt)。权限表新增 support.manage、content.manage 并授予 owner 角色。本次未新增表或外键，ER 图不变。

## 报表与监控扩展（016）

新增时间范围索引 ledger_time ON ledger_transactions (created_at,currency)、user_time ON users (created_at)、order_time ON orders (created_at,id)、rollup_time ON traffic_rollups (grain,bucket)、ticket_time ON tickets (created_at)，支撑按日报表和订单导出。

函数 queue_backlog() RETURNS TABLE(state TEXT, jobs BIGINT)，STABLE，返回 River 任务表中 available、retryable、running、scheduled 状态及 24 小时内 discarded 的数量。函数 known_zone(zone TEXT) RETURNS BOOLEAN，STABLE，判断时区名是否在 pg_timezone_names 中。两者以函数封装，使查询生成器不依赖 River 内部表和系统视图。权限表新增 reports.read 并授予 owner 角色。本次未新增表或外键，ER 图不变。

## 前端站点配置

settings.key = site.public 存储公开站名、介绍、联系信息、帮助文章、软件下载项和三份政策文本，revision 从 1 开始。未配置时读取修订号 0，不允许放入凭证。

## 017 设备命名

登录设备复用 sessions.device_label。订阅设备单独存储 devices.device_label。两者都不参与鉴权，禁止在标签中保存密钥。

## 020 自动续费尝试

### renewal_attempts · 自动续费尝试

只追加，代码不更新或删除记录（决策 0015）。迁移另预置 subscription.renewed 与 subscription.renew_failed 两个 zh-CN 站内信模板。

字段 | 定义 | 说明
---|---|---
`subscription_id` | `UUID NOT NULL REFERENCES subscriptions(id)` | 订阅
`period_end` | `TIMESTAMPTZ NOT NULL` | 尝试时订阅的到期时间，标识到期周期
`attempt` | `SMALLINT NOT NULL CHECK (attempt BETWEEN 1 AND 10)` | 本周期第几次尝试，(subscription_id,period_end,attempt) 唯一
`outcome` | `TEXT NOT NULL CHECK (outcome IN ('renewed','insufficient','unavailable','failed'))` | 成功、余额不足、套餐不可续费、其他失败
`order_id` | `UUID REFERENCES orders(id)` | 续费订单，约束 renewal_order 要求仅 renewed 非空

部分唯一索引 renewal_once (subscription_id,period_end) WHERE outcome='renewed' 保证每个到期周期至多续费一次。

## 021 管理端资金工具

payment_channels 的 known_provider 放宽为 balance、mock、manual，部分唯一索引 single_manual_channel 保证只有一个 manual 渠道，迁移内置停用的 manual 渠道承载人工补单收款。权限表新增 finance.adjust 并授予 owner 角色。账本原因新增 adjustment（决策 0016）。

### balance_adjustments · 余额调整

字段 | 定义 | 说明
---|---|---
`admin_id` | `UUID NOT NULL REFERENCES admins(id)` | 操作管理员
`user_id` | `UUID NOT NULL REFERENCES users(id)` | 目标用户，索引 balance_adjustment_user (user_id,id DESC)
`currency` | `TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$')` | 币种
`amount` | `BIGINT NOT NULL CHECK (amount <> 0)` | 正为补发，负为扣回，最小单位
`reason` | `TEXT NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200)` | 原因，进入审计，不进入日志
`idempotency_key` | `TEXT NOT NULL UNIQUE` | 8 至 128 字符
`request_hash` | `BYTEA NOT NULL` | SHA-256(用户, 币种, 金额, 原因)，32 字节，同键不同内容返回 409
`transaction_id` | `UUID NOT NULL UNIQUE REFERENCES ledger_transactions(id)` | 对应账本凭证

### manual_payments · 人工补单

无独立 id，以 payment_id 为主键。

字段 | 定义 | 说明
---|---|---
`payment_id` | `UUID PRIMARY KEY REFERENCES payments(id)` | manual 渠道的成功支付，external_id 为幂等键
`admin_id` | `UUID NOT NULL REFERENCES admins(id)` | 操作管理员
`order_id` | `UUID NOT NULL UNIQUE REFERENCES orders(id)` | 订单，每单至多一次人工补单
`reason` | `TEXT NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200)` | 线下收款说明

## 022 兑换码与手动重置流量

plan_versions 增加 reset_price BIGINT CHECK (reset_price >= 0)，为空表示不允许用户手动重置流量，0 为免费。权限表新增 redeem.manage 并授予 owner 角色。账本原因新增 redeem 与 traffic_reset，订阅事件原因新增 redeem:days、redeem:traffic 与 reset（决策 0017）。

### redeem_batches · 兑换码批次

字段 | 定义 | 说明
---|---|---
`admin_id` | `UUID NOT NULL REFERENCES admins(id)` | 创建者
`name` | `TEXT NOT NULL` | 去空白后 1 至 80 字符
`kind` | `TEXT NOT NULL CHECK (kind IN ('balance','days','traffic'))` | 权益类型
`amount` | `BIGINT NOT NULL CHECK (amount > 0)` | balance 为币种最小单位，days 为天数（至多 3650），traffic 为 Byte
`currency` | `CHAR(3)` | 仅 balance 且必填（约束 redeem_kind_fields）
`plan_id` | `UUID REFERENCES plans(id)` | days、traffic 可限定套餐，balance 必须为空
`code_count` | `INTEGER NOT NULL CHECK (code_count BETWEEN 1 AND 1000)` | 本批码数
`max_uses` | `INTEGER NOT NULL DEFAULT 1` | 每码总兑换次数，1 至 100000
`starts_at` | `TIMESTAMPTZ NOT NULL` | 生效时间
`ends_at` | `TIMESTAMPTZ NOT NULL` | 截止时间，须晚于 starts_at
`disabled_at` | `TIMESTAMPTZ` | 整批停用时间，已发放权益不回收

### redeem_codes · 兑换码

无 created_at。明文只在生成响应中返回一次。

字段 | 定义 | 说明
---|---|---
`batch_id` | `UUID NOT NULL REFERENCES redeem_batches(id)` | 批次，索引 redeem_code_batch (batch_id,id)
`digest` | `BYTEA NOT NULL UNIQUE` | 规范化码的 SHA-256，32 字节
`hint` | `TEXT NOT NULL CHECK (hint ~ '^[A-Z2-7]{4}$')` | 末 4 位，供管理员核对
`uses` | `INTEGER NOT NULL DEFAULT 0 CHECK (uses >= 0)` | 已兑换次数，兑换事务内锁行加一

### redemptions · 兑换记录

不可变，禁止更新、删除和清空。(code_id,user_id) 唯一，索引 redemption_user (user_id,id)。

字段 | 定义 | 说明
---|---|---
`code_id` | `UUID NOT NULL REFERENCES redeem_codes(id)` | 兑换码
`user_id` | `UUID NOT NULL REFERENCES users(id)` | 兑换用户
`subscription_id` | `UUID REFERENCES subscriptions(id)` | days、traffic 作用的订阅
`transaction_id` | `UUID REFERENCES ledger_transactions(id)` | balance 对应的账本凭证，其他类型为空
