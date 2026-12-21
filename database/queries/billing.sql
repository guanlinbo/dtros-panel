-- name: EnsureAccount :exec
INSERT INTO ledger_accounts(user_id,kind,currency) VALUES ($1,$2,$3)
ON CONFLICT (user_id,kind,currency) DO NOTHING;

-- name: FindAccount :one
SELECT id FROM ledger_accounts WHERE user_id IS NOT DISTINCT FROM sqlc.narg(user_id)::uuid AND kind=$1 AND currency=$2;

-- name: LockAccount :one
SELECT id FROM ledger_accounts WHERE id=$1 FOR UPDATE;

-- name: AccountBalance :one
-- 汇总按 NUMERIC 计算，转回 BIGINT 时溢出会报错并回滚事务。
SELECT coalesce(sum(amount),0)::bigint FROM ledger_entries WHERE account_id=$1;

-- name: AddPosting :one
INSERT INTO ledger_transactions(business_key,currency,order_id,reversal_of,reason)
VALUES ($1,$2,$3,$4,$5) RETURNING id;

-- name: AddEntry :exec
INSERT INTO ledger_entries(transaction_id,account_id,currency,amount) VALUES ($1,$2,$3,$4);

-- name: PostingByKey :one
SELECT id FROM ledger_transactions WHERE business_key=$1;

-- name: Wallet :many
SELECT a.currency,coalesce(sum(e.amount),0)::bigint AS available
FROM ledger_accounts a LEFT JOIN ledger_entries e ON e.account_id=a.id
WHERE a.user_id=$1 AND a.kind='available' GROUP BY a.currency ORDER BY a.currency;

-- name: WalletEntries :many
SELECT e.id,e.created_at,e.currency,e.amount,t.reason,t.order_id
FROM ledger_entries e JOIN ledger_accounts a ON a.id=e.account_id JOIN ledger_transactions t ON t.id=e.transaction_id
WHERE a.user_id=$1 AND a.kind='available' AND (sqlc.narg(cursor_id)::uuid IS NULL OR e.id<sqlc.narg(cursor_id)::uuid)
ORDER BY e.id DESC LIMIT 50;

-- name: LockOrder :one
SELECT * FROM orders WHERE id=$1 AND user_id=$2 FOR UPDATE;

-- name: SetOrderState :exec
UPDATE orders SET state=$2 WHERE id=$1;

-- name: StartPaying :exec
UPDATE orders SET state='paying',reserved=$2,expires_at=clock_timestamp()+make_interval(mins => sqlc.arg(minutes)::int) WHERE id=$1;

-- name: SetReserved :exec
UPDATE orders SET reserved=$2 WHERE id=$1;

-- name: UserOrders :many
SELECT id,created_at,number,kind,state,version_id,subscription_id,amount::text AS amount,currency,expires_at
FROM orders WHERE user_id=$1 AND (sqlc.narg(target)::uuid IS NULL OR id=sqlc.narg(target)::uuid)
AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid)
ORDER BY id DESC LIMIT 50;

-- name: DueOrders :many
SELECT * FROM orders WHERE state='paying' AND expires_at<=now()
ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED;

-- name: TakeStock :exec
UPDATE plans SET stock=stock-1 WHERE id=$1 AND stock>0;

-- name: ReturnStock :exec
UPDATE plans SET stock=stock+1 WHERE id=$1 AND stock IS NOT NULL;

-- name: BalanceChannel :one
SELECT id FROM payment_channels WHERE provider='balance';

-- name: Channel :one
SELECT * FROM payment_channels WHERE id=$1;

-- name: Channels :many
SELECT id,created_at,name,provider,secret_ref,fee_bps,enabled FROM payment_channels ORDER BY id;

-- name: OpenChannels :many
SELECT id,name,provider FROM payment_channels WHERE enabled AND provider<>'balance' ORDER BY id;

-- name: AddChannel :one
INSERT INTO payment_channels(name,provider,secret_ref,fee_bps) VALUES ($1,'mock',$2,$3) RETURNING id;

-- name: EnableChannel :execrows
UPDATE payment_channels SET enabled=$2 WHERE id=$1 AND provider='mock';

-- name: AddPayment :one
INSERT INTO payments(order_id,channel_id,external_id,amount,currency,fee,state)
VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING *;

-- name: PendingPayment :one
SELECT * FROM payments WHERE order_id=$1 AND state='pending' ORDER BY id DESC LIMIT 1;

-- name: FindPayment :one
SELECT p.id,o.user_id FROM payments p JOIN orders o ON o.id=p.order_id WHERE p.channel_id=$1 AND p.external_id=$2;

-- name: LockPayment :one
SELECT * FROM payments WHERE id=$1 FOR UPDATE;

-- name: SetPaymentState :exec
UPDATE payments SET state=$2 WHERE id=$1;

-- name: AddEvent :one
INSERT INTO payment_events(channel_id,event_key,payload_hash) VALUES ($1,$2,$3)
ON CONFLICT (channel_id,event_key) DO NOTHING RETURNING id;

-- name: LockEvent :one
SELECT * FROM payment_events WHERE channel_id=$1 AND event_key=$2 FOR UPDATE;

-- name: MarkEvent :exec
UPDATE payment_events SET processed_at=clock_timestamp() WHERE id=$1;

-- name: AddReconciliation :exec
INSERT INTO reconciliations(payment_id,observed_amount,observed_state) VALUES ($1,$2,$3);

-- name: Reconciliations :many
SELECT r.id,r.created_at,r.payment_id,r.observed_amount::text AS observed_amount,r.observed_state,r.resolved_at,
p.order_id,p.amount::text AS amount,p.currency,p.state AS payment_state
FROM reconciliations r JOIN payments p ON p.id=r.payment_id
WHERE (NOT sqlc.arg(open_only)::boolean OR r.resolved_at IS NULL)
AND (sqlc.narg(cursor_id)::uuid IS NULL OR r.id<sqlc.narg(cursor_id)::uuid)
ORDER BY r.id DESC LIMIT 50;

-- name: ResolveReconciliation :execrows
UPDATE reconciliations SET resolved_at=clock_timestamp() WHERE id=$1 AND resolved_at IS NULL;

-- name: AdminOrder :one
SELECT * FROM orders WHERE id=$1 FOR UPDATE;
