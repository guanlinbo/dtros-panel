-- name: KnownZone :one
SELECT known_zone(sqlc.arg(zone)::text)::boolean;

-- name: FinanceDaily :many
-- 账本日报：按凭证时间在指定时区的日期和币种分组，口径见决策 0009。
SELECT to_char(t.created_at AT TIME ZONE sqlc.arg(zone)::text,'YYYY-MM-DD')::text AS day, t.currency,
coalesce(sum(e.amount) FILTER (WHERE a.kind='revenue' AND e.amount>0),0)::bigint AS gross,
coalesce(-sum(e.amount) FILTER (WHERE a.kind='revenue' AND e.amount<0),0)::bigint AS refunds,
count(DISTINCT t.id) FILTER (WHERE a.kind='revenue' AND e.amount>0)::bigint AS paid_orders,
coalesce(sum(e.amount) FILTER (WHERE a.kind='available' AND t.reason='payment'),0)::bigint AS deposits,
coalesce(-sum(e.amount) FILTER (WHERE a.kind='expense'),0)::bigint AS commission,
coalesce(sum(e.amount) FILTER (WHERE a.kind='clearing' AND t.reason='withdraw_paid'),0)::bigint AS payouts
FROM ledger_transactions t
JOIN ledger_entries e ON e.transaction_id=t.id
JOIN ledger_accounts a ON a.id=e.account_id
WHERE t.created_at>=sqlc.arg(since) AND t.created_at<sqlc.arg(until)
AND (sqlc.arg(filter_currency)::text='' OR t.currency=sqlc.arg(filter_currency))
GROUP BY 1,2 ORDER BY 1,2;

-- name: ActivityDaily :many
WITH days AS (
  SELECT to_char(d,'YYYY-MM-DD')::text AS day FROM generate_series(
    (sqlc.arg(since)::timestamptz AT TIME ZONE sqlc.arg(zone)::text)::date,
    ((sqlc.arg(until)::timestamptz - interval '1 microsecond') AT TIME ZONE sqlc.arg(zone)::text)::date, interval '1 day') d
), u AS (
  SELECT to_char(created_at AT TIME ZONE sqlc.arg(zone)::text,'YYYY-MM-DD') AS day, count(*) AS n FROM users
  WHERE created_at>=sqlc.arg(since) AND created_at<sqlc.arg(until) GROUP BY 1
), o AS (
  SELECT to_char(t.created_at AT TIME ZONE sqlc.arg(zone)::text,'YYYY-MM-DD') AS day, count(DISTINCT t.id) AS n
  FROM ledger_transactions t JOIN ledger_entries e ON e.transaction_id=t.id JOIN ledger_accounts a ON a.id=e.account_id
  WHERE t.created_at>=sqlc.arg(since) AND t.created_at<sqlc.arg(until) AND a.kind='revenue' AND e.amount>0 GROUP BY 1
), tr AS (
  SELECT to_char(created_at AT TIME ZONE sqlc.arg(zone)::text,'YYYY-MM-DD') AS day, count(*) AS n FROM trial_claims
  WHERE created_at>=sqlc.arg(since) AND created_at<sqlc.arg(until) GROUP BY 1
), tk AS (
  SELECT to_char(created_at AT TIME ZONE sqlc.arg(zone)::text,'YYYY-MM-DD') AS day, count(*) AS n FROM tickets
  WHERE created_at>=sqlc.arg(since) AND created_at<sqlc.arg(until) GROUP BY 1
), tf AS (
  SELECT to_char(bucket AT TIME ZONE sqlc.arg(zone)::text,'YYYY-MM-DD') AS day, sum(charged_bytes) AS n FROM traffic_rollups
  WHERE grain='hour' AND bucket>=sqlc.arg(since) AND bucket<sqlc.arg(until) GROUP BY 1
)
SELECT days.day, coalesce(u.n,0)::bigint AS new_users, coalesce(o.n,0)::bigint AS paid_orders, coalesce(tr.n,0)::bigint AS trials,
coalesce(tk.n,0)::bigint AS tickets, coalesce(tf.n,0)::bigint AS charged_bytes
FROM days LEFT JOIN u USING (day) LEFT JOIN o USING (day) LEFT JOIN tr USING (day) LEFT JOIN tk USING (day) LEFT JOIN tf USING (day)
ORDER BY days.day;

-- name: UserCounts :many
SELECT status, count(*)::bigint AS n FROM users GROUP BY status ORDER BY status;

-- name: ActiveSubscriptions :one
SELECT count(*)::bigint FROM subscriptions WHERE state='active' AND starts_at<=now() AND (expires_at IS NULL OR expires_at>now());

-- name: AccountTotals :many
-- 各币种各科目余额合计。用户科目合计为平台对用户的负债。
SELECT a.currency, a.kind, (a.user_id IS NULL)::boolean AS system, coalesce(sum(e.amount),0)::bigint AS balance
FROM ledger_accounts a LEFT JOIN ledger_entries e ON e.account_id=a.id
GROUP BY 1,2,3 ORDER BY 1,2,3;

-- name: PendingWithdrawals :many
SELECT currency, count(*)::bigint AS n, sum(amount)::bigint AS amount FROM withdrawals
WHERE state IN ('pending','approved') GROUP BY currency ORDER BY currency;

-- name: OperationalCounts :one
SELECT
(SELECT count(*) FROM reconciliations WHERE resolved_at IS NULL)::bigint AS open_reconciliations,
(SELECT count(*) FROM tickets WHERE state='open')::bigint AS open_tickets,
(SELECT count(*) FROM tickets WHERE state='waiting')::bigint AS waiting_tickets,
(SELECT count(*) FROM nodes WHERE status='online')::bigint AS nodes_online,
(SELECT count(*) FROM nodes WHERE status='offline')::bigint AS nodes_offline,
(SELECT count(*) FROM nodes WHERE status='maintenance')::bigint AS nodes_maintenance,
(SELECT count(*) FROM notifications WHERE state='pending' AND channel<>'inbox')::bigint AS notifications_pending,
(SELECT count(*) FROM notifications WHERE state='failed' AND created_at>now()-interval '24 hours')::bigint AS notifications_failed,
(SELECT count(*) FROM orders WHERE state='paying' AND expires_at<now()-interval '5 minutes')::bigint AS orders_overdue,
(SELECT count(*) FROM traffic_reports WHERE settled_at IS NULL AND created_at<now()-interval '10 minutes')::bigint AS traffic_stalled,
(SELECT count(*) FROM withdrawals WHERE state IN ('pending','approved'))::bigint AS withdrawals_open;

-- name: QueueCounts :many
SELECT state::text AS state, jobs::bigint AS jobs FROM queue_backlog();

-- name: CouponReport :many
SELECT c.id, c.code, c.currency, count(u.id)::bigint AS used, coalesce(sum(o.discount),0)::bigint AS discount
FROM coupon_uses u JOIN coupons c ON c.id=u.coupon_id JOIN orders o ON o.id=u.order_id
WHERE u.state='used' AND u.created_at>=sqlc.arg(since) AND u.created_at<sqlc.arg(until)
GROUP BY c.id ORDER BY used DESC, c.id LIMIT 100;

-- name: CommissionReport :many
SELECT o.currency, cm.state, count(*)::bigint AS n, sum(cm.amount)::bigint AS amount
FROM commissions cm JOIN orders o ON o.id=cm.order_id
WHERE cm.created_at>=sqlc.arg(since) AND cm.created_at<sqlc.arg(until)
GROUP BY 1,2 ORDER BY 1,2;

-- name: NewReferrals :one
SELECT count(*)::bigint FROM referrals WHERE created_at>=sqlc.arg(since) AND created_at<sqlc.arg(until);

-- name: OrderExport :many
SELECT o.id, o.created_at, o.number, o.user_id, o.kind, o.state, o.subtotal, o.discount, o.amount, o.currency,
coalesce(v.name,'')::text AS plan
FROM orders o LEFT JOIN plan_versions v ON v.id=o.version_id
WHERE o.created_at>=sqlc.arg(since) AND o.created_at<sqlc.arg(until)
AND (sqlc.arg(filter_state)::text='' OR o.state=sqlc.arg(filter_state))
AND (sqlc.arg(filter_currency)::text='' OR o.currency=sqlc.arg(filter_currency))
AND (sqlc.narg(cursor_id)::uuid IS NULL OR o.id>sqlc.narg(cursor_id)::uuid)
ORDER BY o.id LIMIT sqlc.arg(row_limit);

-- name: CommissionExport :many
SELECT cm.id, cm.created_at, r.inviter_id, r.invitee_id, cm.order_id, o.currency, cm.rate_bps, cm.amount, cm.state, cm.release_at
FROM commissions cm JOIN referrals r ON r.id=cm.referral_id JOIN orders o ON o.id=cm.order_id
WHERE cm.created_at>=sqlc.arg(since) AND cm.created_at<sqlc.arg(until)
AND (sqlc.arg(filter_state)::text='' OR cm.state=sqlc.arg(filter_state))
AND (sqlc.arg(filter_currency)::text='' OR o.currency=sqlc.arg(filter_currency))
AND (sqlc.narg(cursor_id)::uuid IS NULL OR cm.id>sqlc.narg(cursor_id)::uuid)
ORDER BY cm.id LIMIT sqlc.arg(row_limit);

-- name: AdminUser :one
SELECT id,created_at,email,status,coalesce(display_name,'')::text AS display_name,verified_at,closed_at FROM users WHERE id=$1;

-- name: AdminUserSubscriptions :many
SELECT s.id,s.created_at,s.state,s.starts_at,s.expires_at,s.auto_renew,v.plan_id,v.name,v.revision
FROM subscriptions s JOIN plan_versions v ON v.id=s.version_id WHERE s.user_id=$1 ORDER BY s.id DESC LIMIT 50;

-- name: AdminUserBalances :many
SELECT a.currency, a.kind, coalesce(sum(e.amount),0)::bigint AS balance
FROM ledger_accounts a LEFT JOIN ledger_entries e ON e.account_id=a.id
WHERE a.user_id=$1 GROUP BY 1,2 ORDER BY 1,2;

-- name: AdminUserOrders :many
SELECT id,created_at,number,kind,state,amount,currency FROM orders WHERE user_id=$1 ORDER BY id DESC LIMIT 20;

-- name: AdminUserOpenTickets :one
SELECT count(*)::bigint FROM tickets WHERE user_id=$1 AND state<>'closed';
