-- name: HitLimit :one
INSERT INTO auth_limits(bucket,hits,expires_at) VALUES ($1,1,now()+interval '1 minute')
ON CONFLICT (bucket) DO UPDATE SET
hits=CASE WHEN auth_limits.expires_at<=now() THEN 1 ELSE auth_limits.hits+1 END,
expires_at=CASE WHEN auth_limits.expires_at<=now() THEN excluded.expires_at ELSE auth_limits.expires_at END
RETURNING hits;

-- name: PruneLimits :exec
DELETE FROM auth_limits WHERE bucket IN (SELECT bucket FROM auth_limits WHERE expires_at<now() LIMIT 2000 FOR UPDATE SKIP LOCKED);

-- name: PruneAuthChallenges :exec
DELETE FROM auth_challenges WHERE id IN (SELECT id FROM auth_challenges WHERE expires_at<now() LIMIT 500 FOR UPDATE SKIP LOCKED);

-- name: PutChallenge :exec
INSERT INTO auth_challenges(digest,user_id,purpose,payload,expires_at) VALUES ($1,$2,$3,$4,now()+interval '5 minutes');

-- name: TakeChallenge :one
DELETE FROM auth_challenges WHERE digest=$1 AND purpose=$2 AND user_id IS NOT DISTINCT FROM sqlc.narg(owner)::uuid
AND expires_at>now() RETURNING payload;

-- name: MailCode :exec
INSERT INTO email_challenges(email,purpose,digest,user_id,expires_at) VALUES ($1,$2,$3,$4,now()+interval '10 minutes');

-- name: AttemptCode :one
UPDATE email_challenges SET attempts=attempts+1,
consumed_at=CASE WHEN email_challenges.digest=sqlc.arg(candidate)::bytea THEN now() ELSE NULL END
WHERE email_challenges.id=(SELECT e.id FROM email_challenges e WHERE e.email=sqlc.arg(email) AND e.purpose=sqlc.arg(purpose)
ORDER BY id DESC LIMIT 1) AND consumed_at IS NULL AND expires_at>clock_timestamp() AND attempts<5
AND user_id IS NOT DISTINCT FROM sqlc.narg(owner)::uuid
RETURNING (consumed_at IS NOT NULL)::boolean AS success;

-- name: Register :one
INSERT INTO users(email,password_hash,status,verified_at) VALUES ($1,$2,$3,now()) RETURNING id;

-- name: RecordInvite :execrows
INSERT INTO referrals(invite_id,inviter_id,invitee_id)
SELECT i.id,i.user_id,sqlc.arg(invitee_id)::uuid FROM invites i JOIN users u ON i.user_id=u.id
WHERE i.code=$1 AND u.status='active';

-- name: FetchUser :one
SELECT * FROM users WHERE email=$1;

-- name: LockUser :one
SELECT * FROM users WHERE id=$1 FOR UPDATE;

-- name: Profile :one
SELECT email,status,coalesce(display_name,'')::text AS display_name,created_at,
EXISTS(SELECT FROM auth_factors WHERE user_id=users.id AND kind='totp') AS totp
FROM users WHERE users.id=$1;

-- name: RenameUser :exec
UPDATE users SET display_name=$2 WHERE id=$1;

-- name: ChangePassword :exec
UPDATE users SET password_hash=$2 WHERE id=$1;

-- name: MarkVerified :exec
UPDATE users SET verified_at=now() WHERE id=$1 AND verified_at IS NULL;

-- name: ChangeEmail :exec
UPDATE users SET email=$2,verified_at=now() WHERE id=$1;

-- name: CloseAccount :exec
UPDATE users SET status='closed',closed_at=now(),password_hash=NULL,display_name=NULL WHERE id=$1;

-- name: Factors :many
SELECT id,kind,material FROM auth_factors WHERE user_id=$1 AND used_at IS NULL;

-- name: SetFactor :exec
INSERT INTO auth_factors(user_id,kind,material) VALUES ($1,$2,$3);

-- name: RemoveFactors :exec
DELETE FROM auth_factors WHERE user_id=$1;

-- name: UseRecovery :execrows
UPDATE auth_factors SET used_at=now() WHERE id=$1 AND used_at IS NULL AND kind='recovery';

-- name: UserStep :execrows
UPDATE users SET last_totp_step=$2 WHERE id=$1 AND last_totp_step<$2;

-- name: BindIdentity :exec
INSERT INTO identities(user_id,provider,subject,public_key) VALUES ($1,$2,$3,$4);

-- name: Identities :many
SELECT * FROM identities WHERE user_id=$1;

-- name: Identity :one
SELECT * FROM identities WHERE provider=$1 AND subject=$2;

-- name: UpdateCredential :execrows
UPDATE identities SET public_key=$2,sign_count=$3 WHERE id=$1 AND public_key=sqlc.arg(previous)::bytea;

-- name: Unbind :execrows
DELETE FROM identities WHERE id=$1 AND user_id=$2;

-- name: InvalidateCodes :exec
UPDATE email_challenges SET consumed_at=now()
WHERE user_id=$1 AND consumed_at IS NULL AND expires_at>now();
