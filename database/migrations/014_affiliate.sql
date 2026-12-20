-- +goose Up
ALTER TABLE coupons
    ADD COLUMN disabled_at TIMESTAMPTZ,
    ADD CONSTRAINT coupon_code CHECK (code ~ '^[A-Z0-9_-]{4,32}$');
CREATE INDEX coupon_page ON coupons(id DESC);

CREATE INDEX invite_owner ON invites(user_id,id);
CREATE INDEX referral_inviter ON referrals(inviter_id,id);
CREATE INDEX commission_referral ON commissions(referral_id,id);

ALTER TABLE withdrawals
    ADD COLUMN destination BYTEA NOT NULL DEFAULT '\x',
    ADD COLUMN reviewed_at TIMESTAMPTZ,
    ADD COLUMN note TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    ADD CONSTRAINT reviewed CHECK ((state = 'pending') = (reviewed_at IS NULL));
ALTER TABLE withdrawals ALTER COLUMN destination DROP DEFAULT;
CREATE UNIQUE INDEX open_withdrawal ON withdrawals(user_id) WHERE state IN ('pending','approved');
CREATE INDEX withdrawal_queue ON withdrawals(state,id);

-- 优惠券使用状态随订单状态同步，任何改变订单状态的路径都在同一事务内释放或确认。
-- +goose StatementBegin
CREATE FUNCTION sync_coupon_use() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.state = 'completed' THEN
        UPDATE coupon_uses SET state = 'used' WHERE order_id = NEW.id AND state = 'reserved';
    ELSIF NEW.state IN ('cancelled', 'expired', 'failed') THEN
        UPDATE coupon_uses SET state = 'released' WHERE order_id = NEW.id AND state = 'reserved';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER coupon_state AFTER UPDATE OF state ON orders FOR EACH ROW
WHEN (OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION sync_coupon_use();

INSERT INTO permissions(code) VALUES ('affiliate.manage') ON CONFLICT DO NOTHING;
INSERT INTO role_permissions(role_id,permission_id)
SELECT r.id,p.id FROM roles r CROSS JOIN permissions p
WHERE r.name='owner' AND p.code='affiliate.manage' ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission_id IN (SELECT id FROM permissions WHERE code='affiliate.manage');
DELETE FROM permissions WHERE code='affiliate.manage';
DROP TRIGGER coupon_state ON orders;
DROP FUNCTION sync_coupon_use();
DROP INDEX withdrawal_queue, open_withdrawal, commission_referral, referral_inviter, invite_owner, coupon_page;
ALTER TABLE withdrawals DROP CONSTRAINT reviewed, DROP COLUMN note, DROP COLUMN reviewed_at, DROP COLUMN destination;
ALTER TABLE coupons DROP CONSTRAINT coupon_code, DROP COLUMN disabled_at;
