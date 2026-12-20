-- name: PublicContent :one
SELECT value,revision FROM settings WHERE key='site.public';

-- name: SetPublicContent :execrows
INSERT INTO settings(key,value,revision)
SELECT 'site.public',sqlc.arg(content)::jsonb,1 WHERE sqlc.arg(expected)::bigint=0 OR EXISTS(SELECT FROM settings WHERE key='site.public')
ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,revision=settings.revision+1 WHERE settings.revision=sqlc.arg(expected)::bigint;

-- name: AdminInfo :one
SELECT a.id,a.email, ARRAY(SELECT DISTINCT p.code FROM admin_roles ar JOIN role_permissions rp ON rp.role_id=ar.role_id
JOIN permissions p ON p.id=rp.permission_id WHERE ar.admin_id=a.id ORDER BY p.code)::text[] AS permissions
FROM admins a WHERE a.id=$1 AND a.enabled;

-- name: ListStaff :many
SELECT id,email,created_at FROM admins WHERE sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid ORDER BY id DESC LIMIT 50;

-- name: ListOrders :many
SELECT id,number,user_id,state,kind,amount::text AS amount,currency,created_at,expires_at FROM orders
WHERE (sqlc.arg(status)::text='' OR state=sqlc.arg(status)::text) AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid)
ORDER BY id DESC LIMIT 50;

-- name: ListEntitlements :many
SELECT s.id,s.user_id,s.version_id,v.name,s.state,s.starts_at,s.expires_at,s.auto_renew
FROM subscriptions s JOIN plan_versions v ON v.id=s.version_id
WHERE (sqlc.arg(status)::text='' OR s.state=sqlc.arg(status)::text) AND (sqlc.narg(cursor_id)::uuid IS NULL OR s.id<sqlc.narg(cursor_id)::uuid)
ORDER BY s.id DESC LIMIT 50;

-- name: SubscriptionNodes :many
SELECT n.id,n.name,n.region,n.status,n.multiplier_bps,n.last_seen_at,array_agg(m.group_id ORDER BY m.group_id)::uuid[] AS group_ids
FROM subscriptions s JOIN plan_groups g ON g.version_id=s.version_id
JOIN node_members m ON m.group_id=g.group_id JOIN nodes n ON m.node_id=n.id
WHERE s.id=$1 AND s.user_id=$2 AND s.state='active' AND starts_at<=now() AND (expires_at IS NULL OR expires_at>now())
GROUP BY n.id ORDER BY n.name;

-- name: OrderSummary :one
SELECT (SELECT p.external_id FROM payments p WHERE p.order_id=o.id ORDER BY p.id DESC LIMIT 1) AS external_id,o.subtotal::text AS subtotal,o.discount::text AS discount,coalesce((SELECT fee FROM payments p WHERE p.order_id=o.id
 ORDER BY p.id DESC LIMIT 1),0)::text AS fee, coalesce(v.name,'')::text AS name,coalesce(v.period,'')::text AS period,
coalesce(v.period_count,0)::bigint AS period_count FROM orders o LEFT JOIN plan_versions v ON v.id=o.version_id WHERE o.id=$1 AND o.user_id=$2;

-- name: RefundTickets :many
SELECT id,state,created_at FROM tickets WHERE refund_order_id=$1 AND user_id=$2 ORDER BY id DESC;
