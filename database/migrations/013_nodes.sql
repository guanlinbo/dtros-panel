-- +goose Up
ALTER TABLE traffic_reports
    ADD COLUMN settled_at TIMESTAMPTZ,
    ADD COLUMN anomaly BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT anomaly_settled CHECK (NOT anomaly OR settled_at IS NOT NULL);
CREATE INDEX pending_reports ON traffic_reports(node_id,subscription_id,epoch,sequence) WHERE settled_at IS NULL;
CREATE INDEX active_node_credentials ON node_credentials(node_id) WHERE revoked_at IS NULL;
CREATE INDEX group_members ON node_members(group_id,node_id);
CREATE INDEX version_receipts ON routing_receipts(routing_version_id,node_id,id);

-- 应用角色无需 DDL 权限即可按月预建分区。兜底区已有目标月份数据时先迁出再挂载。
-- +goose StatementBegin
CREATE FUNCTION ensure_traffic_partitions(ahead INTEGER) RETURNS INTEGER
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    base TIMESTAMP := date_trunc('month', now() AT TIME ZONE 'UTC');
    lo TIMESTAMPTZ;
    hi TIMESTAMPTZ;
    part TEXT;
    created INTEGER := 0;
BEGIN
    IF ahead IS NULL OR ahead < 0 OR ahead > 24 THEN
        RAISE EXCEPTION 'ahead must be between 0 and 24' USING ERRCODE = '22023';
    END IF;
    FOR i IN 0..ahead LOOP
        lo := (base + make_interval(months => i)) AT TIME ZONE 'UTC';
        hi := (base + make_interval(months => i + 1)) AT TIME ZONE 'UTC';
        part := 'traffic_usage_' || to_char(base + make_interval(months => i), 'YYYYMM');
        CONTINUE WHEN to_regclass('public.' || part) IS NOT NULL;
        LOCK TABLE traffic_usage IN ACCESS EXCLUSIVE MODE;
        CONTINUE WHEN to_regclass('public.' || part) IS NOT NULL;
        IF EXISTS (SELECT FROM traffic_usage_default WHERE measured_at >= lo AND measured_at < hi) THEN
            EXECUTE format('CREATE TABLE %I (LIKE traffic_usage INCLUDING DEFAULTS INCLUDING CONSTRAINTS)', part);
            EXECUTE format('INSERT INTO %I SELECT * FROM traffic_usage_default WHERE measured_at >= %L AND measured_at < %L', part, lo, hi);
            DELETE FROM traffic_usage_default WHERE measured_at >= lo AND measured_at < hi;
            EXECUTE format('ALTER TABLE traffic_usage ATTACH PARTITION %I FOR VALUES FROM (%L) TO (%L)', part, lo, hi);
        ELSE
            EXECUTE format('CREATE TABLE %I PARTITION OF traffic_usage FOR VALUES FROM (%L) TO (%L)', part, lo, hi);
        END IF;
        created := created + 1;
    END LOOP;
    RETURN created;
END;
$$;
-- +goose StatementEnd

INSERT INTO permissions(code) VALUES ('nodes.manage'),('routing.manage') ON CONFLICT DO NOTHING;
INSERT INTO role_permissions(role_id,permission_id)
SELECT r.id,p.id FROM roles r CROSS JOIN permissions p
WHERE r.name='owner' AND p.code IN ('nodes.manage','routing.manage') ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission_id IN (SELECT id FROM permissions WHERE code IN ('nodes.manage','routing.manage'));
DELETE FROM permissions WHERE code IN ('nodes.manage','routing.manage');
DROP FUNCTION ensure_traffic_partitions(INTEGER);
DROP INDEX version_receipts,group_members,active_node_credentials,pending_reports;
ALTER TABLE traffic_reports DROP CONSTRAINT anomaly_settled, DROP COLUMN anomaly, DROP COLUMN settled_at;
