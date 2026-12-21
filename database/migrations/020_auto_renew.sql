-- +goose Up
-- 自动续费尝试记录，见决策 0015。只追加：每个到期周期最多若干次尝试，至多一次成功。
CREATE TABLE renewal_attempts (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    subscription_id UUID NOT NULL REFERENCES subscriptions(id),
    period_end TIMESTAMPTZ NOT NULL,
    attempt SMALLINT NOT NULL CHECK (attempt BETWEEN 1 AND 10),
    outcome TEXT NOT NULL CHECK (outcome IN ('renewed', 'insufficient', 'unavailable', 'failed')),
    order_id UUID REFERENCES orders(id),
    UNIQUE (subscription_id, period_end, attempt),
    CONSTRAINT renewal_order CHECK ((outcome = 'renewed') = (order_id IS NOT NULL))
);
CREATE UNIQUE INDEX renewal_once ON renewal_attempts (subscription_id, period_end) WHERE outcome = 'renewed';

-- 预置站内信模板，运营可修改或增加邮件渠道。
INSERT INTO notification_templates(event, locale, channel, subject, body) VALUES
('subscription.renewed', 'zh-CN', 'inbox', '订阅已自动续费',
 '订阅「{{.name}}」已从钱包余额自动续费，新的到期时间为 {{.expires_at}}。扣款明细可在钱包流水中查看。'),
('subscription.renew_failed', 'zh-CN', 'inbox', '订阅自动续费未成功',
 '订阅「{{.name}}」自动续费未成功：{{.reason}}。订阅将于 {{.expires_at}} 到期，请在此之前充值或手动续费。')
ON CONFLICT (event, locale, channel) DO NOTHING;

-- +goose Down
DELETE FROM delivery_attempts WHERE notification_id IN (
    SELECT n.id FROM notifications n JOIN notification_templates t ON t.id = n.template_id
    WHERE t.event IN ('subscription.renewed', 'subscription.renew_failed'));
DELETE FROM notifications WHERE template_id IN (
    SELECT id FROM notification_templates WHERE event IN ('subscription.renewed', 'subscription.renew_failed'));
DELETE FROM notification_templates WHERE event IN ('subscription.renewed', 'subscription.renew_failed');
DROP TABLE renewal_attempts;
