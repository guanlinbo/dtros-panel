-- +goose Up
ALTER TABLE plan_versions
    ADD COLUMN name TEXT,
    ADD COLUMN tier INTEGER NOT NULL DEFAULT 0 CHECK (tier>=0),
    ADD COLUMN publish_xid XID8 NOT NULL DEFAULT pg_current_xact_id();

-- 在迁移事务内持有表锁，历史版本只能从现存目录恢复名称。
ALTER TABLE plan_versions DISABLE TRIGGER immutable;
UPDATE plan_versions v SET name=p.name FROM plans p WHERE v.plan_id=p.id;
ALTER TABLE plan_versions ENABLE TRIGGER immutable;
ALTER TABLE plan_versions ALTER COLUMN name SET NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION stamp_plan() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT name INTO STRICT NEW.name FROM plans WHERE id=NEW.plan_id FOR UPDATE;
    NEW.publish_xid := pg_current_xact_id();
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER stamp_version BEFORE INSERT ON plan_versions FOR EACH ROW EXECUTE FUNCTION stamp_plan();

-- +goose StatementBegin
CREATE FUNCTION guard_group_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM plan_versions WHERE id=NEW.version_id AND publish_xid=pg_current_xact_id()) THEN
        RAISE EXCEPTION 'plan snapshot is sealed' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER freeze_plan_groups BEFORE INSERT ON plan_groups FOR EACH ROW EXECUTE FUNCTION guard_group_snapshot();

CREATE TABLE trial_claims (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID NOT NULL REFERENCES users(id),
    plan_id UUID NOT NULL REFERENCES plans(id),
    subscription_id UUID NOT NULL UNIQUE,
    FOREIGN KEY (subscription_id,user_id) REFERENCES subscriptions(id,user_id),
    UNIQUE(user_id,plan_id)
);
INSERT INTO trial_claims(user_id,plan_id,subscription_id)
SELECT DISTINCT ON (s.user_id,v.plan_id) s.user_id,v.plan_id,s.id
FROM subscriptions s JOIN plan_versions v ON v.id=s.version_id
WHERE v.period='trial' ORDER BY s.user_id,v.plan_id,s.id;
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON trial_claims FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

CREATE INDEX plan_catalog ON plans(sort_weight DESC,id DESC) WHERE public;
CREATE INDEX active_devices ON devices(subscription_id,id) WHERE revoked_at IS NULL;
CREATE INDEX due_subscriptions ON subscriptions(expires_at,id) WHERE state IN ('active','paused');
CREATE INDEX due_periods ON traffic_periods(ends_at,subscription_id) WHERE ends_at IS NOT NULL;
INSERT INTO permissions(code) VALUES ('plans.manage') ON CONFLICT DO NOTHING;
INSERT INTO role_permissions(role_id,permission_id)
SELECT r.id,p.id FROM roles r CROSS JOIN permissions p
WHERE r.name='owner' AND p.code='plans.manage' ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission_id IN (SELECT id FROM permissions WHERE code='plans.manage');
DELETE FROM permissions WHERE code='plans.manage';
DROP INDEX plan_catalog,active_devices,due_subscriptions,due_periods;
DROP TABLE trial_claims;
DROP TRIGGER freeze_plan_groups ON plan_groups;
DROP TRIGGER stamp_version ON plan_versions;
DROP FUNCTION guard_group_snapshot(),stamp_plan();
ALTER TABLE plan_versions DROP COLUMN name,DROP COLUMN tier,DROP COLUMN publish_xid;
