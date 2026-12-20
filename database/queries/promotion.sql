-- name: AddCoupon :one
INSERT INTO coupons(code,kind,value,currency,minimum,plan_id,user_id,new_only,total_limit,user_limit,starts_at,ends_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id;

-- name: AdminCoupons :many
SELECT c.*,(SELECT count(*) FROM coupon_uses u WHERE u.coupon_id=c.id AND u.state IN ('reserved','used'))::bigint AS taken
FROM coupons c WHERE sqlc.narg(cursor_id)::uuid IS NULL OR c.id<sqlc.narg(cursor_id)::uuid ORDER BY c.id DESC LIMIT 50;

-- name: DisableCoupon :execrows
UPDATE coupons SET disabled_at=clock_timestamp() WHERE id=$1 AND disabled_at IS NULL;

-- name: LockCouponByCode :one
SELECT * FROM coupons WHERE code=$1 FOR UPDATE;

-- name: CouponTaken :one
SELECT count(*)::bigint AS total,count(*) FILTER (WHERE o.user_id=sqlc.arg(user_id))::bigint AS mine
FROM coupon_uses u JOIN orders o ON o.id=u.order_id WHERE u.coupon_id=$1 AND u.state IN ('reserved','used');

-- name: HasPaidOrder :one
SELECT EXISTS(SELECT 1 FROM orders WHERE user_id=$1 AND kind<>'deposit'
AND state IN ('paid','fulfilling','completed','refunding','refunded'))::boolean;

-- name: AddCouponUse :exec
INSERT INTO coupon_uses(coupon_id,order_id,state) VALUES ($1,$2,'reserved');

-- name: OrderCouponUse :one
SELECT state FROM coupon_uses WHERE order_id=$1;

-- name: CountInvites :one
SELECT count(*)::bigint FROM invites WHERE user_id=$1;

-- name: AddInvite :one
INSERT INTO invites(user_id,code,first_bps,renew_bps) VALUES ($1,$2,$3,$4) RETURNING *;

-- name: UserInvites :many
SELECT i.id,i.created_at,i.code,i.first_bps,i.renew_bps,
(SELECT count(*) FROM referrals r WHERE r.invite_id=i.id)::bigint AS referrals
FROM invites i WHERE i.user_id=$1 ORDER BY i.id DESC LIMIT 20;

-- name: SetInviteRates :execrows
UPDATE invites SET first_bps=$2,renew_bps=$3 WHERE id=$1;

-- name: ReferralFor :one
SELECT r.id,r.inviter_id,i.first_bps,i.renew_bps FROM referrals r JOIN invites i ON i.id=r.invite_id WHERE r.invitee_id=$1;

-- name: PriorCommission :one
SELECT EXISTS(SELECT 1 FROM commissions WHERE referral_id=$1 AND state<>'reversed')::boolean;

-- name: AddCommission :one
INSERT INTO commissions(referral_id,order_id,rate_bps,amount,release_at,state)
VALUES ($1,$2,$3,$4,clock_timestamp()+make_interval(hours=>sqlc.arg(hold_hours)::integer),'frozen') RETURNING id;

-- name: LockOrderCommission :one
SELECT c.id,c.amount,c.state,r.inviter_id,o.currency FROM commissions c
JOIN referrals r ON r.id=c.referral_id JOIN orders o ON o.id=c.order_id WHERE c.order_id=$1 FOR UPDATE OF c;

-- name: DueCommissions :many
SELECT c.id,c.amount,c.state,r.inviter_id,o.currency FROM commissions c
JOIN referrals r ON r.id=c.referral_id JOIN orders o ON o.id=c.order_id
WHERE c.state='frozen' AND c.release_at<=now() ORDER BY c.release_at,c.id LIMIT 100 FOR UPDATE OF c SKIP LOCKED;

-- name: SetCommissionState :exec
UPDATE commissions SET state=$2 WHERE id=$1;

-- name: UserCommissions :many
SELECT c.id,c.created_at,c.rate_bps,c.amount,c.release_at,c.state,o.currency FROM commissions c
JOIN referrals r ON r.id=c.referral_id JOIN orders o ON o.id=c.order_id
WHERE r.inviter_id=$1 AND (sqlc.narg(cursor_id)::uuid IS NULL OR c.id<sqlc.narg(cursor_id)::uuid)
ORDER BY c.id DESC LIMIT 50;

-- name: AffiliateBalances :many
SELECT a.kind,a.currency,coalesce(sum(e.amount),0)::bigint AS balance
FROM ledger_accounts a LEFT JOIN ledger_entries e ON e.account_id=a.id
WHERE a.user_id=$1 AND a.kind IN ('commission','frozen') GROUP BY a.kind,a.currency ORDER BY a.currency,a.kind;

-- name: PostingReason :one
SELECT reason FROM ledger_transactions WHERE business_key=$1;

-- name: AddWithdrawal :one
INSERT INTO withdrawals(user_id,amount,currency,state,request_key,destination)
VALUES ($1,$2,$3,'pending',$4,$5) ON CONFLICT (user_id,request_key) DO NOTHING RETURNING *;

-- name: WithdrawalByKey :one
SELECT * FROM withdrawals WHERE user_id=$1 AND request_key=$2;

-- name: LockWithdrawal :one
SELECT * FROM withdrawals WHERE id=$1 FOR UPDATE;

-- name: FindWithdrawal :one
SELECT * FROM withdrawals WHERE id=$1;

-- name: ReviewWithdrawal :exec
UPDATE withdrawals SET state=$2,reviewer_id=$3,reviewed_at=coalesce(reviewed_at,clock_timestamp()),note=$4 WHERE id=$1;

-- name: UserWithdrawals :many
SELECT id,created_at,amount,currency,state,reviewed_at,note FROM withdrawals
WHERE user_id=$1 AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid) ORDER BY id DESC LIMIT 50;

-- name: AdminWithdrawals :many
SELECT id,created_at,user_id,amount,currency,state,reviewer_id,reviewed_at,note FROM withdrawals
WHERE (sqlc.narg(state)::text IS NULL OR state=sqlc.narg(state)::text)
AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid) ORDER BY id DESC LIMIT 50;

-- name: GetSetting :one
SELECT value FROM settings WHERE key=$1;

-- name: PutSetting :exec
INSERT INTO settings(key,value,revision) VALUES ($1,$2,1)
ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value,revision=settings.revision+1;
