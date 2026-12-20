-- +goose Up
-- reserved 只在开始支付时对有限库存扣减后置真，释放时据此回补。
ALTER TABLE orders ADD COLUMN reserved BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX paying_orders ON orders(expires_at,id) WHERE state='paying';
CREATE INDEX order_page ON orders(user_id,id DESC);

ALTER TABLE payment_channels ADD CONSTRAINT known_provider CHECK (provider IN ('balance','mock'));
CREATE UNIQUE INDEX single_balance_channel ON payment_channels(provider) WHERE provider='balance';
INSERT INTO payment_channels(name,provider,secret_ref,fee_bps,enabled) VALUES ('balance','balance','none',0,true);
CREATE INDEX payment_order ON payments(order_id);

CREATE INDEX open_reconciliations ON reconciliations(id) WHERE resolved_at IS NULL;
CREATE INDEX ledger_order ON ledger_transactions(order_id) WHERE order_id IS NOT NULL;

INSERT INTO permissions(code) VALUES ('billing.manage') ON CONFLICT DO NOTHING;
INSERT INTO role_permissions(role_id,permission_id)
SELECT r.id,p.id FROM roles r CROSS JOIN permissions p
WHERE r.name='owner' AND p.code='billing.manage' ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission_id IN (SELECT id FROM permissions WHERE code='billing.manage');
DELETE FROM permissions WHERE code='billing.manage';
DROP INDEX ledger_order,open_reconciliations,payment_order,single_balance_channel,order_page,paying_orders;
-- 已有余额支付记录时外键会阻止删除，开发空库之外不应回退。
DELETE FROM payment_channels WHERE provider='balance';
ALTER TABLE payment_channels DROP CONSTRAINT known_provider;
ALTER TABLE orders DROP COLUMN reserved;
