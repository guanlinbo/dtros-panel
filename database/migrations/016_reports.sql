-- 报表与监控：时间范围索引和 reports.read 权限。见 docs/decisions/0009-reports.md。

-- +goose Up
CREATE INDEX ledger_time ON ledger_transactions(created_at, currency);
CREATE INDEX user_time ON users(created_at);
CREATE INDEX order_time ON orders(created_at, id);
CREATE INDEX rollup_time ON traffic_rollups(grain, bucket);
CREATE INDEX ticket_time ON tickets(created_at);

-- 队列积压与时区校验以函数封装，查询生成器不解析函数体，River 内部表和系统视图因此不进入生成代码的依赖。
-- +goose StatementBegin
CREATE FUNCTION queue_backlog() RETURNS TABLE(state TEXT, jobs BIGINT) LANGUAGE sql STABLE AS $$
    SELECT j.state::text, count(*) FROM river_job j
    WHERE j.state IN ('available','retryable','running','scheduled')
       OR (j.state='discarded' AND j.finalized_at > now() - interval '24 hours')
    GROUP BY 1 ORDER BY 1
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION known_zone(zone TEXT) RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
    SELECT EXISTS(SELECT 1 FROM pg_timezone_names WHERE name = zone)
$$;
-- +goose StatementEnd

INSERT INTO permissions(code) VALUES ('reports.read') ON CONFLICT DO NOTHING;
INSERT INTO role_permissions(role_id,permission_id)
SELECT r.id,p.id FROM roles r CROSS JOIN permissions p
WHERE r.name='owner' AND p.code='reports.read' ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission_id IN (SELECT id FROM permissions WHERE code='reports.read');
DELETE FROM permissions WHERE code='reports.read';
DROP FUNCTION known_zone(TEXT);
DROP FUNCTION queue_backlog();
DROP INDEX ticket_time, rollup_time, order_time, user_time, ledger_time;
