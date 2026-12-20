-- name: NewAdmin :one
INSERT INTO admins(email,password_hash,totp_secret) VALUES ($1,$2,$3) RETURNING id;

-- name: AdminByEmail :one
SELECT * FROM admins WHERE email=$1;

-- name: AdminStep :execrows
UPDATE admins SET last_totp_step=$2 WHERE id=$1 AND enabled AND last_totp_step<$2;

-- name: LockAdmin :one
SELECT * FROM admins WHERE id=$1 AND enabled FOR UPDATE;

-- name: NewRole :one
INSERT INTO roles(name) VALUES ($1) RETURNING id;

-- name: GrantRole :exec
INSERT INTO admin_roles(admin_id,role_id) VALUES ($1,$2) ON CONFLICT DO NOTHING;

-- name: RevokeRole :exec
DELETE FROM admin_roles WHERE admin_id=$1 AND role_id=$2;

-- name: GrantPermission :exec
WITH permission AS (
 INSERT INTO permissions(code) VALUES ($1) ON CONFLICT(code) DO UPDATE SET code=excluded.code RETURNING id
)
INSERT INTO role_permissions(role_id,permission_id) SELECT $2,id FROM permission;

-- name: Allowed :one
SELECT EXISTS(SELECT FROM admin_roles ar JOIN role_permissions rp ON rp.role_id=ar.role_id
JOIN permissions p ON p.id=rp.permission_id WHERE ar.admin_id=$1 AND p.code=$2);

-- name: AdminRoles :many
SELECT r.id,r.name,coalesce(array_agg(p.code ORDER BY p.code) FILTER(WHERE p.id IS NOT NULL),'{}')::text[] AS permissions
FROM roles r LEFT JOIN role_permissions rp ON rp.role_id=r.id LEFT JOIN permissions p ON rp.permission_id=p.id
GROUP BY r.id ORDER BY r.id;

-- name: UserPage :many
SELECT id,email,status,created_at FROM users WHERE
(sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid)
AND (sqlc.arg(filter_status)::text='' OR status=sqlc.arg(filter_status))
ORDER BY id DESC LIMIT 50;

-- name: BulkStatus :execrows
UPDATE users SET status=sqlc.arg(new_status) WHERE id=ANY(sqlc.arg(ids)::uuid[]) AND status=sqlc.arg(old_status);

-- name: BulkRevoke :exec
UPDATE sessions SET revoked_at=now() WHERE user_id=ANY(sqlc.arg(ids)::uuid[]) AND revoked_at IS NULL;

-- name: Audit :exec
INSERT INTO audit_events(admin_id,action,target,request_id,details) VALUES ($1,$2,$3,$4,$5);

-- name: AuditPage :many
SELECT * FROM audit_events WHERE sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid ORDER BY id DESC LIMIT 50;
