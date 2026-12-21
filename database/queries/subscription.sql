-- name: DBTime :one
SELECT clock_timestamp()::timestamptz;

-- name: TrialID :one
SELECT subscription_id FROM trial_claims WHERE user_id=$1 AND plan_id=$2;

-- name: ClaimTrial :exec
INSERT INTO trial_claims(user_id,plan_id,subscription_id) VALUES ($1,$2,$3);

-- name: AddSubscription :one
INSERT INTO subscriptions(user_id,version_id,state,starts_at,expires_at)
VALUES ($1,$2,'active',$3,$4) RETURNING *;

-- name: LockOwned :one
SELECT * FROM subscriptions WHERE id=$1 AND user_id=$2 FOR UPDATE;

-- name: Owned :one
SELECT id FROM subscriptions WHERE id=$1 AND user_id=$2;

-- name: SaveSubscription :exec
UPDATE subscriptions SET version_id=$2,state=$3,starts_at=$4,expires_at=$5,auto_renew=$6 WHERE id=$1;

-- name: RecordSubscription :exec
INSERT INTO subscription_events(subscription_id,version_id,state,reason) VALUES ($1,$2,$3,$4);

-- name: Subscriptions :many
SELECT s.id,s.version_id,v.plan_id,v.name,v.revision,v.period,s.state,s.auto_renew,s.starts_at,s.expires_at,
v.device_limit,v.rate_bps,v.renewable,v.upgradable,v.reset_rule,v.reset_price,v.currency,
coalesce(p.quota_bytes,v.quota_bytes)::bigint AS quota_bytes,
coalesce(p.bonus_bytes,0)::bigint AS bonus_bytes,coalesce(p.used_bytes,0)::bigint AS used_bytes,
EXISTS(SELECT 1 FROM subscription_keys k WHERE k.subscription_id=s.id AND k.revoked_at IS NULL) AS has_key,
statement_timestamp()::timestamptz AS observed_at
FROM subscriptions s JOIN plan_versions v ON v.id=s.version_id
LEFT JOIN LATERAL (SELECT * FROM traffic_periods t WHERE t.subscription_id=s.id
 AND t.starts_at<=statement_timestamp() AND (t.ends_at IS NULL OR t.ends_at>statement_timestamp())
 ORDER BY t.starts_at DESC LIMIT 1) p ON true
WHERE s.user_id=$1 AND (sqlc.narg(target)::uuid IS NULL OR s.id=sqlc.narg(target)::uuid)
AND (sqlc.narg(cursor_id)::uuid IS NULL OR s.id<sqlc.narg(cursor_id)::uuid)
ORDER BY s.id DESC LIMIT 50;

-- name: SubEvents :many
SELECT id,created_at,version_id,state,reason FROM subscription_events
WHERE subscription_id=$1 AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid)
ORDER BY id DESC LIMIT 50;

-- name: EndKeys :exec
UPDATE subscription_keys SET revoked_at=clock_timestamp() WHERE subscription_id=$1 AND revoked_at IS NULL;

-- name: AddKey :exec
INSERT INTO subscription_keys(subscription_id,digest) VALUES ($1,$2);

-- name: AddPeriod :one
INSERT INTO traffic_periods(subscription_id,starts_at,ends_at,quota_bytes) VALUES ($1,$2,$3,$4) RETURNING *;

-- name: LatestPeriod :one
SELECT * FROM traffic_periods WHERE subscription_id=$1 ORDER BY starts_at DESC LIMIT 1 FOR UPDATE;

-- name: EndPeriod :exec
UPDATE traffic_periods SET ends_at=$2 WHERE id=$1;

-- name: AddBonus :exec
UPDATE traffic_periods SET bonus_bytes=bonus_bytes+sqlc.arg(extra)::bigint WHERE id=$1;

-- name: ExpireBatch :execrows
WITH due AS (
 SELECT id FROM subscriptions WHERE state IN ('active','paused') AND expires_at<=now()
 ORDER BY expires_at,id LIMIT 500 FOR UPDATE SKIP LOCKED
), expired AS (
 UPDATE subscriptions s SET state='expired',auto_renew=false FROM due WHERE s.id=due.id
 RETURNING s.id,s.version_id
)
INSERT INTO subscription_events(subscription_id,version_id,state,reason)
SELECT id,version_id,'expired','deadline' FROM expired;

-- name: ResetDue :many
SELECT s.* FROM subscriptions s
WHERE s.state IN ('active','paused') AND (s.expires_at IS NULL OR s.expires_at>now())
AND (SELECT t.ends_at FROM traffic_periods t WHERE t.subscription_id=s.id ORDER BY t.starts_at DESC LIMIT 1)<=now()
ORDER BY s.id LIMIT 100 FOR UPDATE OF s SKIP LOCKED;
