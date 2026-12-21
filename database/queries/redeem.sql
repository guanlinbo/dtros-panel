-- name: AddRedeemBatch :one
INSERT INTO redeem_batches(admin_id,name,kind,amount,currency,plan_id,code_count,max_uses,starts_at,ends_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id;

-- name: AddRedeemCode :exec
INSERT INTO redeem_codes(batch_id,digest,hint) VALUES ($1,$2,$3);

-- name: RedeemBatches :many
SELECT b.id,b.created_at,b.name,b.kind,b.amount,b.currency,b.plan_id,b.code_count,b.max_uses,b.starts_at,b.ends_at,b.disabled_at,
(SELECT count(*) FROM redemptions r JOIN redeem_codes c ON c.id=r.code_id WHERE c.batch_id=b.id)::bigint AS redeemed
FROM redeem_batches b WHERE sqlc.narg(cursor_id)::uuid IS NULL OR b.id<sqlc.narg(cursor_id)::uuid
ORDER BY b.id DESC LIMIT 50;

-- name: RedeemBatchCodes :many
SELECT id,hint,uses FROM redeem_codes WHERE batch_id=$1 ORDER BY id;

-- name: DisableRedeemBatch :execrows
UPDATE redeem_batches SET disabled_at=now() WHERE id=$1 AND disabled_at IS NULL;

-- name: LockRedeemCode :one
SELECT c.id,c.uses,b.kind,b.amount,b.currency,b.plan_id,b.max_uses,b.starts_at,b.ends_at,b.disabled_at
FROM redeem_codes c JOIN redeem_batches b ON b.id=c.batch_id WHERE c.digest=$1 FOR UPDATE OF c;

-- name: Redeemed :one
SELECT EXISTS (SELECT FROM redemptions WHERE code_id=$1 AND user_id=$2);

-- name: UseRedeemCode :exec
UPDATE redeem_codes SET uses=uses+1 WHERE id=$1;

-- name: AddRedemption :exec
INSERT INTO redemptions(code_id,user_id,subscription_id,transaction_id) VALUES ($1,$2,$3,$4);

-- name: ExtendSubscription :exec
UPDATE subscriptions SET expires_at=expires_at+make_interval(days => sqlc.arg(days)::int) WHERE id=$1;

-- name: ResetPeriod :one
INSERT INTO traffic_periods(subscription_id,starts_at,ends_at,quota_bytes,bonus_bytes) VALUES ($1,$2,$3,$4,$5) RETURNING *;
