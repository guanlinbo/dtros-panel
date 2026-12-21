-- +goose Up
-- 管理端资金工具，见决策 0016。余额调整与人工补单都写不可变账本，这里只保存操作元数据与幂等键。
ALTER TABLE payment_channels DROP CONSTRAINT known_provider;
ALTER TABLE payment_channels ADD CONSTRAINT known_provider CHECK (provider IN ('balance','mock','manual'));
CREATE UNIQUE INDEX single_manual_channel ON payment_channels(provider) WHERE provider='manual';
-- 人工收款渠道保持停用：用户不能选择，只由管理员补单写入。
INSERT INTO payment_channels(name,provider,secret_ref,fee_bps,enabled) VALUES ('manual','manual','none',0,false);

CREATE TABLE balance_adjustments (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    admin_id UUID NOT NULL REFERENCES admins(id),
    user_id UUID NOT NULL REFERENCES users(id),
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    amount BIGINT NOT NULL CHECK (amount <> 0),
    reason TEXT NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200),
    idempotency_key TEXT NOT NULL UNIQUE CHECK (char_length(idempotency_key) BETWEEN 8 AND 128),
    request_hash BYTEA NOT NULL CHECK (octet_length(request_hash) = 32),
    transaction_id UUID NOT NULL UNIQUE REFERENCES ledger_transactions(id)
);
CREATE INDEX balance_adjustment_user ON balance_adjustments(user_id, id DESC);

CREATE TABLE manual_payments (
    payment_id UUID PRIMARY KEY REFERENCES payments(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    admin_id UUID NOT NULL REFERENCES admins(id),
    order_id UUID NOT NULL UNIQUE REFERENCES orders(id),
    reason TEXT NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200)
);

INSERT INTO permissions(code) VALUES ('finance.adjust') ON CONFLICT DO NOTHING;
INSERT INTO role_permissions(role_id,permission_id)
SELECT r.id,p.id FROM roles r CROSS JOIN permissions p
WHERE r.name='owner' AND p.code='finance.adjust' ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission_id IN (SELECT id FROM permissions WHERE code='finance.adjust');
DELETE FROM permissions WHERE code='finance.adjust';
DROP TABLE manual_payments;
DROP TABLE balance_adjustments;
-- 已有人工收款记录时外键会阻止删除，开发空库之外不应回退。
DELETE FROM payment_channels WHERE provider='manual';
DROP INDEX single_manual_channel;
ALTER TABLE payment_channels DROP CONSTRAINT known_provider;
ALTER TABLE payment_channels ADD CONSTRAINT known_provider CHECK (provider IN ('balance','mock'));
