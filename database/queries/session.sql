-- name: StartSession :one
INSERT INTO sessions(user_id,admin_id,device_label,expires_at)
VALUES ($1,$2,$3,CASE WHEN $2::uuid IS NULL THEN now()+interval '30 days' ELSE now()+interval '8 hours' END)
RETURNING *;

-- name: StoreRefresh :exec
INSERT INTO refresh_tokens(session_id,digest,parent_id,expires_at) VALUES ($1,$2,$3,$4);

-- name: FindRefresh :one
SELECT session_id FROM refresh_tokens WHERE digest=$1;

-- name: RefreshState :one
SELECT id,consumed_at FROM refresh_tokens WHERE digest=$1 AND expires_at>clock_timestamp() FOR UPDATE;

-- name: ConsumeRefresh :exec
UPDATE refresh_tokens SET consumed_at=now() WHERE id=$1;

-- name: LockSession :one
SELECT * FROM sessions WHERE id=$1 AND expires_at>clock_timestamp() AND revoked_at IS NULL FOR UPDATE;

-- name: LiveSession :one
SELECT s.* FROM sessions s LEFT JOIN users u ON s.user_id=u.id LEFT JOIN admins a ON s.admin_id=a.id
WHERE s.id=$1 AND s.expires_at>now() AND s.revoked_at IS NULL AND (u.status='active' OR a.enabled);

-- name: EndSession :exec
UPDATE sessions SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL;

-- name: EndUserSessions :exec
UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL;

-- name: RevokeDevice :execrows
UPDATE sessions SET revoked_at=now() WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL;

-- name: Devices :many
SELECT id,device_label,created_at,expires_at FROM sessions
WHERE user_id=$1 AND revoked_at IS NULL AND expires_at>now()
AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid) ORDER BY id DESC LIMIT 50;

-- name: LogLogin :exec
INSERT INTO login_events(user_id,admin_id,source,success) VALUES ($1,$2,$3,$4);

-- name: LoginHistory :many
SELECT id,created_at,host(source)::text AS source,success FROM login_events WHERE user_id=$1
AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid) ORDER BY id DESC LIMIT 50;

-- name: RenameSession :execrows
UPDATE sessions SET device_label=$1 WHERE id=$2 AND user_id=$3
AND revoked_at IS NULL AND expires_at>clock_timestamp();
