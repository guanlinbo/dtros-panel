#!/bin/sh
# 恢复后只读检查。输出聚合数量，不打印用户、目标或密钥数据。
set -eu
db=${1:?指定已恢复的演练库}
case "$db" in ''|dtros|[0-9]*|*[!a-z0-9_]*) echo "invalid drill database" >&2; exit 2;; esac
[ "${#db}" -le 63 ]
docker compose exec -T postgres psql -X -v ON_ERROR_STOP=1 -U dtros -d "$db" <<'SQL'
BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL statement_timeout='2min';
DO $$
BEGIN
    IF (SELECT coalesce(max(version_id),0) FROM goose_db_version WHERE is_applied) <> 18
        OR to_regclass('public.river_job') IS NULL
        OR NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='ledger_entries'::regclass
                        AND tgname='entries_balanced' AND tgenabled IN ('O','A'))
    THEN RAISE EXCEPTION 'schema check failed'; END IF;

    IF EXISTS (SELECT t.id FROM ledger_transactions t LEFT JOIN ledger_entries e
               ON e.transaction_id=t.id AND e.currency=t.currency
               GROUP BY t.id HAVING count(e.id)<2 OR sum(e.amount)<>0)
    THEN RAISE EXCEPTION 'invalid ledger transaction'; END IF;

    IF EXISTS (SELECT FROM routing_policies p LEFT JOIN routing_versions v
               ON v.policy_id=p.id AND v.revision=p.active_revision
               WHERE p.active_revision IS NOT NULL AND
               (v.published_at IS NULL OR v.digest IS NULL OR octet_length(v.digest)<>32))
    THEN RAISE EXCEPTION 'invalid active policy'; END IF;
    IF EXISTS (SELECT FROM routing_receipts r JOIN routing_versions v ON v.id=r.routing_version_id
               WHERE r.state='applied' AND r.digest IS DISTINCT FROM v.digest)
    THEN RAISE EXCEPTION 'routing receipt mismatch'; END IF;
END
$$;
SELECT (SELECT count(*) FROM users) AS users,
       (SELECT count(*) FROM subscriptions) AS subscriptions,
       (SELECT count(*) FROM ledger_transactions) AS postings,
       (SELECT count(*) FROM routing_policies WHERE active_revision IS NOT NULL) AS active_policies,
       (SELECT count(*) FROM routing_rules) AS rules,
       (SELECT count(*) FROM attachments) AS attachment_records;
COMMIT;
SQL
