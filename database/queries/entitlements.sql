-- name: Intent :one
SELECT * FROM orders WHERE user_id=$1 AND idempotency_key=$2;

-- name: NewIntent :one
INSERT INTO orders(number,user_id,kind,state,version_id,subscription_id,subtotal,discount,amount,currency,snapshot,idempotency_key,request_hash,expires_at)
VALUES ($1,$2,$3,'pending',$4,$5,$6,sqlc.arg(discount)::bigint,$6-sqlc.arg(discount)::bigint,$7,$8,$9,$10,clock_timestamp()+interval '15 minutes') RETURNING *;

-- name: LockIntent :one
SELECT * FROM orders WHERE id=$1 FOR UPDATE;

-- name: Paid :one
SELECT EXISTS(SELECT FROM payments WHERE order_id=$1 AND state='succeeded' AND amount=$2 AND currency=$3);

-- name: Fulfilled :one
SELECT subscription_id FROM fulfillments WHERE order_id=$1;

-- name: Deliver :exec
INSERT INTO fulfillments(order_id,subscription_id,details) VALUES ($1,$2,'{}');

-- name: CompleteIntent :exec
UPDATE orders SET state='completed' WHERE id=$1;

-- name: RecordIntent :exec
INSERT INTO order_events(order_id,state,reason) VALUES ($1,$2,$3);

-- name: ExpireIntents :execrows
WITH due AS (
 SELECT id FROM orders WHERE state='pending' AND expires_at<=now() ORDER BY expires_at,id LIMIT 500 FOR UPDATE SKIP LOCKED
), expired AS (
 UPDATE orders o SET state='expired' FROM due WHERE o.id=due.id RETURNING o.id
)
INSERT INTO order_events(order_id,state,reason) SELECT id,'expired','deadline' FROM expired;
