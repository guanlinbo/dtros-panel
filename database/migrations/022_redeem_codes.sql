-- +goose Up
-- 兑换码与用户手动重置流量，见决策 0017。
-- 兑换码明文只在生成时返回一次，库内保存 SHA-256 摘要（码含 100 位随机熵，摘要不依赖可轮换的应用密钥）。
CREATE TABLE redeem_batches (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    admin_id UUID NOT NULL REFERENCES admins(id),
    name TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 80),
    kind TEXT NOT NULL CHECK (kind IN ('balance', 'days', 'traffic')),
    amount BIGINT NOT NULL CHECK (amount > 0),
    currency CHAR(3) CHECK (currency ~ '^[A-Z]{3}$'),
    plan_id UUID REFERENCES plans(id),
    code_count INTEGER NOT NULL CHECK (code_count BETWEEN 1 AND 1000),
    max_uses INTEGER NOT NULL DEFAULT 1 CHECK (max_uses BETWEEN 1 AND 100000),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    disabled_at TIMESTAMPTZ,
    CHECK (ends_at > starts_at),
    -- 余额类必须有币种且不限套餐；时长与流量类作用于用户现有订阅，可限定套餐。
    CONSTRAINT redeem_kind_fields CHECK ((kind = 'balance') = (currency IS NOT NULL) AND (kind <> 'balance' OR plan_id IS NULL)),
    CONSTRAINT redeem_days CHECK (kind <> 'days' OR amount <= 3650)
);
CREATE INDEX redeem_batch_page ON redeem_batches(id DESC);

CREATE TABLE redeem_codes (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    batch_id UUID NOT NULL REFERENCES redeem_batches(id),
    digest BYTEA NOT NULL UNIQUE CHECK (octet_length(digest) = 32),
    -- 末 4 位明文字符，仅供管理员核对，不足以猜出完整码。
    hint TEXT NOT NULL CHECK (hint ~ '^[A-Z2-7]{4}$'),
    uses INTEGER NOT NULL DEFAULT 0 CHECK (uses >= 0)
);
CREATE INDEX redeem_code_batch ON redeem_codes(batch_id, id);

CREATE TABLE redemptions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    code_id UUID NOT NULL REFERENCES redeem_codes(id),
    user_id UUID NOT NULL REFERENCES users(id),
    subscription_id UUID REFERENCES subscriptions(id),
    -- 余额类对应的账本凭证；时长与流量类为空，变更记入 subscription_events。
    transaction_id UUID REFERENCES ledger_transactions(id),
    UNIQUE (code_id, user_id)
);
CREATE INDEX redemption_user ON redemptions(user_id, id);
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON redemptions FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

-- 手动重置流量的价格（套餐币种最小单位）。为空表示不允许用户手动重置，0 表示免费。
ALTER TABLE plan_versions ADD COLUMN reset_price BIGINT CHECK (reset_price >= 0);

INSERT INTO permissions(code) VALUES ('redeem.manage') ON CONFLICT DO NOTHING;
INSERT INTO role_permissions(role_id,permission_id)
SELECT r.id,p.id FROM roles r CROSS JOIN permissions p
WHERE r.name='owner' AND p.code='redeem.manage' ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission_id IN (SELECT id FROM permissions WHERE code='redeem.manage');
DELETE FROM permissions WHERE code='redeem.manage';
ALTER TABLE plan_versions DROP COLUMN reset_price;
DROP TABLE redemptions;
DROP TABLE redeem_codes;
DROP TABLE redeem_batches;
