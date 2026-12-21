# 全量实体关系图

按领域拆图，跨域父实体在引用处重现。连线标注外键列，复合引用按主体列标注，唯一性见[数据字典](dictionary.md)。虚线表示可空引用。物理分区继承父实体。

## 身份与权限

```mermaid
erDiagram
    users {
        uuid id PK
    }
    admins {
        uuid id PK
    }
    roles {
        uuid id PK
    }
    permissions {
        uuid id PK
    }
    admin_roles {
        uuid id PK
    }
    admins ||--o{ admin_roles : admin_id
    roles ||--o{ admin_roles : role_id
    role_permissions {
        uuid id PK
    }
    roles ||--o{ role_permissions : role_id
    permissions ||--o{ role_permissions : permission_id
    identities {
        uuid id PK
    }
    users ||--o{ identities : user_id
    auth_factors {
        uuid id PK
    }
    users ||--o{ auth_factors : user_id
    sessions {
        uuid id PK
        text device_label
    }
    users |o..o{ sessions : user_id
    admins |o..o{ sessions : admin_id
    refresh_tokens {
        uuid id PK
    }
    sessions ||--o{ refresh_tokens : session_id
    refresh_tokens |o..o| refresh_tokens : parent_id
    email_challenges {
        uuid id PK
    }
    login_events {
        uuid id PK
    }
    users |o..o{ login_events : user_id
    admins |o..o{ login_events : admin_id
    audit_events {
        uuid id PK
    }
    admins |o..o{ audit_events : admin_id
    settings {
        uuid id PK
    }
```

## 套餐订阅与节点

```mermaid
erDiagram
    node_groups {
        uuid id PK
    }
    nodes {
        uuid id PK
    }
    node_members {
        uuid id PK
    }
    nodes ||--o{ node_members : node_id
    node_groups ||--o{ node_members : group_id
    node_credentials {
        uuid id PK
    }
    nodes ||--o{ node_credentials : node_id
    node_endpoints {
        uuid node_id PK
        text protocol PK
    }
    nodes ||--o{ node_endpoints : node_id
    node_samples {
        uuid id PK
    }
    nodes ||--o{ node_samples : node_id
    plans {
        uuid id PK
    }
    plan_versions {
        uuid id PK
    }
    plans ||--o{ plan_versions : plan_id
    plan_groups {
        uuid id PK
    }
    plan_versions ||--o{ plan_groups : version_id
    node_groups ||--o{ plan_groups : group_id
    subscriptions {
        uuid id PK
    }
    users ||--o{ subscriptions : user_id
    plan_versions ||--o{ subscriptions : version_id
    subscription_events {
        uuid id PK
    }
    subscriptions ||--o{ subscription_events : subscription_id
    plan_versions ||--o{ subscription_events : version_id
    subscription_keys {
        uuid id PK
    }
    subscriptions ||--o{ subscription_keys : subscription_id
    devices {
        uuid id PK
        text device_label
    }
    subscriptions ||--o{ devices : subscription_id
    subscription_access {
        uuid id PK
    }
    subscription_keys ||--o{ subscription_access : key_id
    devices |o..o{ subscription_access : device_id
```

## 访问路由

```mermaid
erDiagram
    routing_policies {
        uuid id PK
    }
    node_groups |o..o{ routing_policies : group_id
    nodes |o..o{ routing_policies : node_id
    plan_versions |o..o{ routing_policies : version_id
    subscriptions |o..o{ routing_policies : subscription_id
    routing_versions {
        uuid id PK
    }
    routing_policies ||--o{ routing_versions : policy_id
    admins ||--o{ routing_versions : admin_id
    routing_rules {
        uuid id PK
    }
    routing_versions ||--o{ routing_rules : routing_version_id
    routing_receipts {
        uuid id PK
    }
    nodes ||--o{ routing_receipts : node_id
    routing_versions ||--o{ routing_receipts : routing_version_id
    routing_versions |o..o| routing_policies : active_revision
```

## 订单与结算

```mermaid
erDiagram
    coupons {
        uuid id PK
    }
    plans |o..o{ coupons : plan_id
    users |o..o{ coupons : user_id
    orders {
        uuid id PK
    }
    users ||--o{ orders : user_id
    plan_versions |o..o{ orders : version_id
    subscriptions |o..o{ orders : subscription_id
    order_events {
        uuid id PK
    }
    orders ||--o{ order_events : order_id
    admins |o..o{ order_events : admin_id
    fulfillments {
        uuid id PK
    }
    orders ||--o| fulfillments : order_id
    subscriptions |o..o{ fulfillments : subscription_id
    coupon_uses {
        uuid id PK
    }
    coupons ||--o{ coupon_uses : coupon_id
    orders ||--o| coupon_uses : order_id
    payment_channels {
        uuid id PK
    }
    payments {
        uuid id PK
    }
    orders ||--o{ payments : order_id
    payment_channels ||--o{ payments : channel_id
    payment_events {
        uuid id PK
    }
    payment_channels ||--o{ payment_events : channel_id
    refunds {
        uuid id PK
    }
    payments ||--o{ refunds : payment_id
    reconciliations {
        uuid id PK
    }
    payments ||--o{ reconciliations : payment_id
    ledger_accounts {
        uuid id PK
    }
    users |o..o{ ledger_accounts : user_id
    ledger_transactions {
        uuid id PK
    }
    orders |o..o{ ledger_transactions : order_id
    ledger_transactions |o..o{ ledger_transactions : reversal_of
    ledger_entries {
        uuid id PK
    }
    ledger_transactions ||--o{ ledger_entries : transaction_id
    ledger_accounts ||--o{ ledger_entries : account_id
    renewal_attempts {
        uuid id PK
    }
    subscriptions ||--o{ renewal_attempts : subscription_id
    orders |o..o| renewal_attempts : order_id
    balance_adjustments {
        uuid id PK
    }
    admins ||--o{ balance_adjustments : admin_id
    users ||--o{ balance_adjustments : user_id
    ledger_transactions ||--o| balance_adjustments : transaction_id
    manual_payments {
        uuid payment_id PK
    }
    payments ||--o| manual_payments : payment_id
    orders ||--o| manual_payments : order_id
    admins ||--o{ manual_payments : admin_id
    redeem_batches {
        uuid id PK
    }
    admins ||--o{ redeem_batches : admin_id
    plans |o..o{ redeem_batches : plan_id
    redeem_codes {
        uuid id PK
    }
    redeem_batches ||--o{ redeem_codes : batch_id
    redemptions {
        uuid id PK
    }
    redeem_codes ||--o{ redemptions : code_id
    users ||--o{ redemptions : user_id
    subscriptions |o..o{ redemptions : subscription_id
    ledger_transactions |o..o| redemptions : transaction_id
```

## 计量与报表

```mermaid
erDiagram
    traffic_periods {
        uuid id PK
    }
    subscriptions ||--o{ traffic_periods : subscription_id
    traffic_reports {
        uuid id PK
    }
    nodes ||--o{ traffic_reports : node_id
    subscriptions ||--o{ traffic_reports : subscription_id
    traffic_usage {
        timestamptz measured_at PK
        uuid id PK
    }
    traffic_reports ||--o{ traffic_usage : report_id
    subscriptions ||--o{ traffic_usage : subscription_id
    traffic_periods ||--o{ traffic_usage : period_id
    traffic_rollups {
        uuid id PK
    }
    subscriptions ||--o{ traffic_rollups : subscription_id
    nodes ||--o{ traffic_rollups : node_id
```

## 推广与提现

```mermaid
erDiagram
    invites {
        uuid id PK
    }
    users ||--o{ invites : user_id
    referrals {
        uuid id PK
    }
    invites ||--o{ referrals : invite_id
    users ||--o{ referrals : inviter_id
    users ||--o| referrals : invitee_id
    commissions {
        uuid id PK
    }
    referrals ||--o{ commissions : referral_id
    orders ||--o| commissions : order_id
    withdrawals {
        uuid id PK
    }
    users ||--o{ withdrawals : user_id
    admins |o..o{ withdrawals : reviewer_id
```

## 工单与通知

```mermaid
erDiagram
    tickets {
        uuid id PK
        uuid refund_order_id FK
    }
    orders |o..o{ tickets : refund_order_id
    users ||--o{ tickets : user_id
    admins |o..o{ tickets : assignee_id
    ticket_messages {
        uuid id PK
    }
    tickets ||--o{ ticket_messages : ticket_id
    users |o..o{ ticket_messages : user_id
    admins |o..o{ ticket_messages : admin_id
    attachments {
        uuid id PK
    }
    ticket_messages ||--o{ attachments : message_id
    announcements {
        uuid id PK
    }
    admins ||--o{ announcements : admin_id
    notification_templates {
        uuid id PK
    }
    notifications {
        uuid id PK
    }
    users |o..o{ notifications : user_id
    admins |o..o{ notifications : admin_id
    notification_templates ||--o{ notifications : template_id
    delivery_attempts {
        uuid id PK
    }
    notifications ||--o{ delivery_attempts : notification_id
```

## 身份扩展（010）

```mermaid
erDiagram
    users |o..o{ auth_challenges : user_id
    users |o..o{ email_challenges : user_id
    auth_challenges {
        uuid id PK
        bytea digest UK
    }
    auth_limits {
        bytea bucket PK
    }
```

## 套餐与订阅扩展（011）

```mermaid
erDiagram
    users ||--o{ trial_claims : user_id
    plans ||--o{ trial_claims : plan_id
    subscriptions ||--o| trial_claims : subscription_id
    trial_claims {
        uuid id PK
        uuid user_id FK
        uuid plan_id FK
        uuid subscription_id FK
    }
```

站点公开内容复用 settings 单行版本号，不增加实体或关联。
