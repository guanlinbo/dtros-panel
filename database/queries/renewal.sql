-- name: RenewalDue :many
-- 到期窗口内、开启自动续费、本周期未成功、未超次数且距上次尝试已过重试间隔的订阅。
SELECT s.id,s.user_id,s.expires_at,
(SELECT count(*) FROM renewal_attempts a WHERE a.subscription_id=s.id AND a.period_end=s.expires_at)::int AS attempts
FROM subscriptions s
WHERE s.auto_renew AND s.state='active' AND s.expires_at>clock_timestamp()
AND s.expires_at<=clock_timestamp()+make_interval(secs => sqlc.arg(window_seconds)::int)
AND NOT EXISTS (SELECT 1 FROM renewal_attempts a WHERE a.subscription_id=s.id AND a.period_end=s.expires_at
 AND (a.outcome='renewed' OR a.created_at>clock_timestamp()-make_interval(secs => sqlc.arg(retry_seconds)::int)))
AND (SELECT count(*) FROM renewal_attempts a WHERE a.subscription_id=s.id AND a.period_end=s.expires_at)<sqlc.arg(max_attempts)::int
ORDER BY s.expires_at,s.id LIMIT sqlc.arg(batch)::int;

-- name: LockRenewal :one
-- 复核仍可自动续费并锁定订阅，防止并发重复处理。
SELECT s.*,v.name FROM subscriptions s JOIN plan_versions v ON v.id=s.version_id
WHERE s.id=$1 AND s.expires_at=$2 AND s.auto_renew AND s.state='active' AND s.expires_at>clock_timestamp()
FOR UPDATE OF s;

-- name: AddRenewalAttempt :execrows
INSERT INTO renewal_attempts(subscription_id,period_end,attempt,outcome,order_id) VALUES ($1,$2,$3,$4,$5)
ON CONFLICT DO NOTHING;

-- name: AvailableBalance :one
SELECT coalesce(sum(e.amount),0)::bigint FROM ledger_accounts a LEFT JOIN ledger_entries e ON e.account_id=a.id
WHERE a.user_id=$1 AND a.kind='available' AND a.currency=$2;

-- name: LastRenewal :one
SELECT a.created_at,a.period_end,a.attempt,a.outcome FROM renewal_attempts a JOIN subscriptions s ON s.id=a.subscription_id
WHERE a.subscription_id=$1 AND s.user_id=$2 ORDER BY a.id DESC LIMIT 1;
