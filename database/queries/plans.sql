-- name: CreatePlan :one
INSERT INTO plans(name) VALUES ($1) RETURNING id;

-- name: LockPlan :one
SELECT * FROM plans WHERE id=$1 FOR UPDATE;

-- name: CurrentRevision :one
SELECT coalesce(max(revision),0)::bigint FROM plan_versions WHERE plan_id=$1;

-- name: PublishPlan :one
INSERT INTO plan_versions(plan_id,revision,description,period,period_count,price,currency,quota_bytes,device_limit,rate_bps,renewable,upgradable,reset_rule,tier,reset_price)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
RETURNING id;

-- name: RenamePlan :exec
UPDATE plans SET name=$2 WHERE id=$1;

-- name: CatalogSettings :exec
UPDATE plans SET public=$2,sort_weight=$3,stock=$4 WHERE id=$1;

-- name: ConsumeStock :execrows
UPDATE plans SET stock=stock-1 WHERE id=$1 AND (stock IS NULL OR stock>0);

-- name: SetPlanGroups :exec
INSERT INTO plan_groups(version_id,group_id)
SELECT sqlc.arg(version_id)::uuid,unnest(sqlc.arg(group_ids)::uuid[]);

-- name: AddGroup :one
INSERT INTO node_groups(name) VALUES ($1) RETURNING id;

-- name: Groups :many
SELECT id,name FROM node_groups WHERE sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid ORDER BY id DESC LIMIT 50;

-- name: PlanTerms :one
SELECT id,plan_id,name,revision,description,period,period_count,price,currency,quota_bytes,device_limit,rate_bps,renewable,upgradable,reset_rule,tier,reset_price
FROM plan_versions WHERE id=$1;

-- name: Catalog :many
SELECT v.id AS version_id,v.plan_id,v.name,v.revision,v.description,v.period,v.period_count,v.price::text AS price,v.currency,
v.quota_bytes::text AS quota_bytes,v.device_limit,v.rate_bps::text AS rate_bps,v.renewable,v.upgradable,v.reset_rule,v.tier,v.reset_price,
p.public,p.sort_weight,p.stock,
ARRAY(SELECT g.group_id FROM plan_groups g WHERE g.version_id=v.id ORDER BY g.group_id)::uuid[] AS group_ids
FROM plans p JOIN plan_versions v ON p.id=v.plan_id
LEFT JOIN plans anchor ON anchor.id=sqlc.narg(cursor_id)::uuid
WHERE (sqlc.arg(include_hidden)::boolean OR p.public)
AND (sqlc.narg(cursor_id)::uuid IS NULL OR (p.sort_weight,p.id)<(anchor.sort_weight,anchor.id))
AND v.revision=(SELECT max(x.revision) FROM plan_versions x WHERE x.plan_id=p.id)
ORDER BY p.sort_weight DESC,p.id DESC LIMIT 50;

-- name: Versions :many
SELECT v.id AS version_id,v.plan_id,v.name,v.revision,v.description,v.period,v.period_count,v.price::text AS price,v.currency,
v.quota_bytes::text AS quota_bytes,v.device_limit,v.rate_bps::text AS rate_bps,v.renewable,v.upgradable,v.reset_rule,v.tier,v.reset_price,
ARRAY(SELECT g.group_id FROM plan_groups g WHERE g.version_id=v.id ORDER BY g.group_id)::uuid[] AS group_ids
FROM plan_versions v WHERE v.plan_id=$1 AND (sqlc.narg(cursor_id)::uuid IS NULL OR v.id<sqlc.narg(cursor_id)::uuid)
ORDER BY v.id DESC LIMIT 50;
