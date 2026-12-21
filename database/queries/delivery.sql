-- name: FindKey :one
SELECT k.id,k.subscription_id,s.user_id FROM subscription_keys k JOIN subscriptions s ON s.id=k.subscription_id WHERE k.digest=$1;

-- name: CanDownload :one
SELECT EXISTS(SELECT 1 FROM subscription_keys k JOIN subscriptions s ON s.id=k.subscription_id JOIN users u ON u.id=s.user_id
WHERE k.id=$1 AND k.revoked_at IS NULL AND u.status='active' AND s.state='active'
AND s.starts_at<=clock_timestamp() AND (s.expires_at IS NULL OR s.expires_at>clock_timestamp()));

-- name: FindDevice :one
SELECT id,revoked_at FROM devices WHERE subscription_id=$1 AND fingerprint=$2;

-- name: CountDevices :one
SELECT count(*) FROM devices WHERE subscription_id=$1 AND revoked_at IS NULL;

-- name: AddDevice :one
INSERT INTO devices(subscription_id,fingerprint,last_seen_at) VALUES ($1,$2,clock_timestamp()) RETURNING id;

-- name: TouchDevice :exec
UPDATE devices SET last_seen_at=clock_timestamp() WHERE id=$1;

-- name: DropDevice :execrows
UPDATE devices SET revoked_at=clock_timestamp() WHERE id=$1 AND subscription_id=$2 AND revoked_at IS NULL;

-- name: SubDevices :many
SELECT id,created_at,last_seen_at,revoked_at,device_label FROM devices WHERE subscription_id=$1
AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid) ORDER BY id DESC LIMIT 50;

-- name: LogDownload :exec
INSERT INTO subscription_access(key_id,device_id,format,success) VALUES ($1,$2,$3,$4);

-- name: AccessHistory :many
SELECT a.id,a.created_at,a.device_id,a.format,a.success FROM subscription_access a
JOIN subscription_keys k ON a.key_id=k.id WHERE k.subscription_id=$1
AND (sqlc.narg(cursor_id)::uuid IS NULL OR a.id<sqlc.narg(cursor_id)::uuid) ORDER BY a.id DESC LIMIT 50;

-- name: VisibleNodes :many
SELECT n.id,n.name,n.region,n.endpoint FROM nodes n
WHERE n.status='online' AND EXISTS (
 SELECT 1 FROM plan_groups g JOIN node_members m ON g.group_id=m.group_id WHERE g.version_id=$1 AND m.node_id=n.id
) ORDER BY n.id;

-- name: ImportSource :one
SELECT k.digest,s.version_id FROM subscription_keys k
JOIN subscriptions s ON s.id=k.subscription_id
WHERE s.id=$1 AND s.user_id=$2 AND k.revoked_at IS NULL AND s.state='active'
AND s.starts_at<=clock_timestamp() AND (s.expires_at IS NULL OR s.expires_at>clock_timestamp());

-- name: RenameSubscriptionDevice :execrows
UPDATE devices d SET device_label=$1 FROM subscriptions s
WHERE d.id=$2 AND d.subscription_id=$3 AND d.revoked_at IS NULL
AND s.id=d.subscription_id AND s.user_id=$4 AND s.state<>'revoked';

-- name: VisibleEndpoints :many
SELECT e.node_id,e.protocol,e.host,e.port,e.server_name,e.reality_public_key,e.reality_short_id,e.flow,e.obfs_password
FROM node_endpoints e JOIN nodes n ON n.id=e.node_id
WHERE n.status='online' AND EXISTS (
 SELECT 1 FROM plan_groups g JOIN node_members m ON g.group_id=m.group_id WHERE g.version_id=$1 AND m.node_id=n.id
) ORDER BY e.node_id, array_position(ARRAY['vless_reality','hysteria2','anytls','trojan'], e.protocol);
