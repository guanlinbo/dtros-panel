-- 管理端用户与资金工具，见决策 0016。

-- name: AdminCreateUser :one
INSERT INTO users(email,status,display_name) VALUES ($1,$2,$3) RETURNING id;

-- name: AdminEditUser :exec
UPDATE users SET email=sqlc.arg(email),display_name=sqlc.narg(display_name),
verified_at=CASE WHEN email=sqlc.arg(email) THEN verified_at ELSE NULL END
WHERE id=sqlc.arg(id);

-- name: RevokeUserSessions :exec
UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL;

-- name: AdjustmentByKey :one
SELECT * FROM balance_adjustments WHERE idempotency_key=$1;

-- name: AddAdjustment :one
INSERT INTO balance_adjustments(admin_id,user_id,currency,amount,reason,idempotency_key,request_hash,transaction_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id;

-- name: ManualChannel :one
SELECT id FROM payment_channels WHERE provider='manual';

-- name: AddManualPayment :exec
INSERT INTO manual_payments(payment_id,admin_id,order_id,reason) VALUES ($1,$2,$3,$4);

-- name: ManualPaymentByOrder :one
SELECT p.id,p.external_id FROM manual_payments m JOIN payments p ON p.id=m.payment_id WHERE m.order_id=$1;

-- name: RecordAdminIntent :exec
INSERT INTO order_events(order_id,state,admin_id,reason) VALUES ($1,$2,$3,$4);

-- name: UserBalances :many
SELECT a.currency,coalesce(sum(e.amount),0)::bigint AS available
FROM ledger_accounts a LEFT JOIN ledger_entries e ON e.account_id=a.id
WHERE a.user_id=$1 AND a.kind='available' GROUP BY a.currency ORDER BY a.currency;
