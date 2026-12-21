-- name: AddNode :one
INSERT INTO nodes(name,region,tags,endpoint,api_version,status,multiplier_bps)
VALUES ($1,$2,$3,$4,1,'offline',$5) RETURNING id;

-- name: AddNodeCredential :exec
INSERT INTO node_credentials(node_id,digest,expires_at) VALUES ($1,$2,clock_timestamp()+make_interval(days => sqlc.arg(days)::int));

-- name: RevokeNodeCredentials :exec
UPDATE node_credentials SET revoked_at=clock_timestamp() WHERE node_id=$1 AND revoked_at IS NULL;

-- name: NodeByToken :one
SELECT n.* FROM node_credentials c JOIN nodes n ON n.id=c.node_id
WHERE c.digest=$1 AND c.revoked_at IS NULL AND c.expires_at>clock_timestamp();

-- name: LockNode :one
SELECT * FROM nodes WHERE id=$1 FOR UPDATE;

-- name: SetNodeMode :exec
UPDATE nodes SET multiplier_bps=$2,
status=CASE WHEN sqlc.arg(maintenance)::boolean THEN 'maintenance' WHEN status='maintenance' THEN 'offline' ELSE status END
WHERE id=$1;

-- name: AdminNodes :many
SELECT n.id,n.created_at,n.name,n.region,n.tags,n.endpoint,n.status,n.multiplier_bps,n.last_seen_at,
ARRAY(SELECT m.group_id FROM node_members m WHERE m.node_id=n.id ORDER BY m.group_id)::uuid[] AS group_ids
FROM nodes n WHERE sqlc.narg(cursor_id)::uuid IS NULL OR n.id<sqlc.narg(cursor_id)::uuid
ORDER BY n.id DESC LIMIT 50;

-- name: Beat :exec
UPDATE nodes SET last_seen_at=clock_timestamp(),
status=CASE WHEN status='maintenance' THEN status ELSE 'online' END WHERE id=$1;

-- name: AddSample :exec
INSERT INTO node_samples(node_id,load_bps,connections) VALUES ($1,$2,$3);

-- name: MarkOffline :execrows
UPDATE nodes SET status='offline'
WHERE status='online' AND (last_seen_at IS NULL OR last_seen_at<now()-make_interval(secs => sqlc.arg(seconds)::int));

-- name: LockGroup :one
SELECT id FROM node_groups WHERE id=$1 FOR UPDATE;

-- name: AddMember :exec
INSERT INTO node_members(node_id,group_id) VALUES ($1,$2) ON CONFLICT DO NOTHING;

-- name: DropMember :execrows
DELETE FROM node_members WHERE node_id=$1 AND group_id=$2;

-- name: SnapshotNode :one
SELECT * FROM nodes WHERE id=$1;

-- name: NodeUsers :many
SELECT s.id AS subscription_id,k.id AS key_id,v.device_limit,v.rate_bps,s.version_id,s.expires_at
FROM subscriptions s
JOIN users u ON u.id=s.user_id AND u.status='active' AND u.verified_at IS NOT NULL
JOIN plan_versions v ON v.id=s.version_id
JOIN subscription_keys k ON k.subscription_id=s.id AND k.revoked_at IS NULL
LEFT JOIN LATERAL (SELECT t.quota_bytes,t.bonus_bytes,t.used_bytes FROM traffic_periods t
 WHERE t.subscription_id=s.id AND t.starts_at<=clock_timestamp() AND (t.ends_at IS NULL OR t.ends_at>clock_timestamp())
 ORDER BY t.starts_at DESC LIMIT 1) p ON true
WHERE s.state='active' AND s.starts_at<=clock_timestamp() AND (s.expires_at IS NULL OR s.expires_at>clock_timestamp())
AND coalesce(p.quota_bytes,v.quota_bytes)::numeric+coalesce(p.bonus_bytes,0)>coalesce(p.used_bytes,0)
AND EXISTS (SELECT 1 FROM plan_groups g JOIN node_members m ON m.group_id=g.group_id
 WHERE g.version_id=s.version_id AND m.node_id=sqlc.arg(node_id))
ORDER BY s.id;

-- name: AddPolicy :one
INSERT INTO routing_policies(name,scope,group_id,node_id,version_id,subscription_id)
VALUES ($1,$2,$3,$4,$5,$6) RETURNING id;

-- name: LockPolicy :one
SELECT * FROM routing_policies WHERE id=$1 FOR UPDATE;

-- name: NextRoutingRevision :one
SELECT (coalesce(max(revision),0)+1)::bigint FROM routing_versions WHERE policy_id=$1;

-- name: AddRoutingVersion :one
INSERT INTO routing_versions(policy_id,revision,default_action,admin_id) VALUES ($1,$2,$3,$4) RETURNING id;

-- name: AddRoutingRule :exec
INSERT INTO routing_rules(routing_version_id,priority,action,kind,domain,network,country)
VALUES ($1,$2,$3,$4,sqlc.narg(domain),sqlc.narg(network)::cidr,sqlc.narg(country));

-- name: LockRoutingVersion :one
SELECT * FROM routing_versions WHERE id=$1 FOR UPDATE;

-- name: VersionRules :many
SELECT priority,action,kind,coalesce(domain,network::text,country)::text AS target
FROM routing_rules WHERE routing_version_id=$1 ORDER BY priority;

-- name: PublishRouting :exec
UPDATE routing_versions SET published_at=clock_timestamp(),digest=$2 WHERE id=$1;

-- name: ActivateRouting :exec
UPDATE routing_policies SET active_revision=$2 WHERE id=$1;

-- name: Policies :many
SELECT id,created_at,name,scope,group_id,node_id,version_id,subscription_id,active_revision FROM routing_policies
WHERE sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid ORDER BY id DESC LIMIT 50;

-- name: PolicyVersions :many
SELECT id,created_at,revision,default_action,published_at,digest,admin_id FROM routing_versions
WHERE policy_id=$1 AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid)
ORDER BY id DESC LIMIT 50;

-- name: NodeRouting :many
SELECT p.id AS policy_id,p.scope,p.group_id,p.node_id,p.version_id AS plan_version_id,p.subscription_id,
v.id AS version_id,v.revision,v.default_action,v.digest
FROM routing_policies p JOIN routing_versions v ON v.policy_id=p.id AND v.revision=p.active_revision
WHERE p.scope='global' OR p.node_id=sqlc.arg(node_id)
OR p.group_id IN (SELECT m.group_id FROM node_members m WHERE m.node_id=sqlc.arg(node_id))
OR p.version_id IN (SELECT g.version_id FROM plan_groups g JOIN node_members m ON m.group_id=g.group_id WHERE m.node_id=sqlc.arg(node_id))
OR p.subscription_id IN (SELECT s.id FROM subscriptions s JOIN plan_groups g ON g.version_id=s.version_id
 JOIN node_members m ON m.group_id=g.group_id WHERE m.node_id=sqlc.arg(node_id) AND s.state IN ('active','paused'))
ORDER BY p.id;

-- name: PublishedVersion :one
SELECT v.id,v.digest FROM routing_versions v WHERE v.id=$1 AND v.published_at IS NOT NULL;

-- name: AddReceipt :exec
INSERT INTO routing_receipts(node_id,routing_version_id,state,digest,error_code) VALUES ($1,$2,$3,$4,$5);

-- name: VersionReceipts :many
SELECT DISTINCT ON (node_id) node_id,created_at,state,digest,error_code FROM routing_receipts
WHERE routing_version_id=$1 ORDER BY node_id,id DESC;

-- name: LockServedSubscription :one
SELECT s.* FROM subscriptions s WHERE s.id=$1 AND EXISTS (
 SELECT 1 FROM plan_groups g JOIN node_members m ON m.group_id=g.group_id WHERE g.version_id=s.version_id AND m.node_id=sqlc.arg(node_id)
) FOR UPDATE OF s;

-- name: AddReport :one
INSERT INTO traffic_reports(node_id,subscription_id,epoch,sequence,measured_at,upload_total,download_total)
VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (node_id,subscription_id,epoch,sequence) DO NOTHING RETURNING id;

-- name: FindReport :one
SELECT * FROM traffic_reports WHERE node_id=$1 AND subscription_id=$2 AND epoch=$3 AND sequence=$4;

-- name: SettledHead :one
SELECT coalesce(max(sequence),-1)::bigint FROM traffic_reports
WHERE node_id=$1 AND subscription_id=$2 AND epoch=$3 AND settled_at IS NOT NULL;

-- name: Baseline :one
SELECT * FROM traffic_reports WHERE node_id=$1 AND subscription_id=$2 AND epoch=$3
AND settled_at IS NOT NULL AND NOT anomaly ORDER BY sequence DESC LIMIT 1;

-- name: PendingReports :many
SELECT * FROM traffic_reports WHERE node_id=$1 AND subscription_id=$2 AND epoch=$3 AND settled_at IS NULL
ORDER BY sequence LIMIT 1000;

-- name: SettleReport :exec
UPDATE traffic_reports SET settled_at=clock_timestamp(),anomaly=$2 WHERE id=$1;

-- name: PeriodAt :one
SELECT * FROM traffic_periods WHERE subscription_id=$1 AND starts_at<=sqlc.arg(at)::timestamptz
AND (ends_at IS NULL OR ends_at>sqlc.arg(at)::timestamptz) FOR UPDATE;

-- name: SubscriptionByID :one
SELECT * FROM subscriptions WHERE id=$1;

-- name: AddUsage :exec
INSERT INTO traffic_usage(report_id,subscription_id,period_id,measured_at,upload_bytes,download_bytes,multiplier_bps,charged_bytes)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8);

-- name: ChargePeriod :exec
UPDATE traffic_periods SET used_bytes=LEAST(used_bytes::numeric+sqlc.arg(charged)::bigint,9223372036854775807)::bigint WHERE id=$1;

-- name: AddRollup :exec
INSERT INTO traffic_rollups(subscription_id,node_id,grain,bucket,upload_bytes,download_bytes,charged_bytes)
VALUES ($1,$2,'hour',date_trunc('hour',sqlc.arg(at)::timestamptz,'UTC'),$3,$4,$5)
ON CONFLICT (subscription_id,node_id,grain,bucket) DO UPDATE SET
upload_bytes=LEAST(traffic_rollups.upload_bytes::numeric+EXCLUDED.upload_bytes,9223372036854775807)::bigint,
download_bytes=LEAST(traffic_rollups.download_bytes::numeric+EXCLUDED.download_bytes,9223372036854775807)::bigint,
charged_bytes=LEAST(traffic_rollups.charged_bytes::numeric+EXCLUDED.charged_bytes,9223372036854775807)::bigint;

-- name: EnsurePartitions :one
SELECT ensure_traffic_partitions(sqlc.arg(ahead)::integer)::integer;

-- name: UsageRollups :many
SELECT node_id,bucket,upload_bytes::text AS upload_bytes,download_bytes::text AS download_bytes,charged_bytes::text AS charged_bytes
FROM traffic_rollups WHERE subscription_id=$1 AND grain='hour'
AND (sqlc.narg(before)::timestamptz IS NULL OR bucket<sqlc.narg(before)::timestamptz)
ORDER BY bucket DESC,node_id LIMIT 200;

-- name: CountNodeCredentials :one
SELECT count(*) FROM node_credentials WHERE node_id=$1 AND revoked_at IS NULL AND expires_at>clock_timestamp();

-- name: RevokeOtherNodeCredentials :execrows
UPDATE node_credentials SET revoked_at=clock_timestamp() WHERE node_id=$1 AND digest<>$2 AND revoked_at IS NULL;

-- name: DropNodeEndpoints :exec
DELETE FROM node_endpoints WHERE node_id=$1;

-- name: AddNodeEndpoint :exec
INSERT INTO node_endpoints(node_id,protocol,host,port,server_name,reality_public_key,reality_short_id,flow,obfs_password)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9);

-- name: AdminNodeEndpoints :many
SELECT node_id,protocol,host,port,server_name,reported_at FROM node_endpoints
WHERE node_id = ANY(sqlc.arg(node_ids)::uuid[])
ORDER BY node_id, array_position(ARRAY['vless_reality','hysteria2','anytls','trojan'], protocol);
