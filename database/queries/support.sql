-- name: OpenTicketCount :one
SELECT count(*)::bigint FROM tickets WHERE user_id=$1 AND state<>'closed';

-- name: AddTicket :one
INSERT INTO tickets(user_id,category,subject,priority,state,refund_order_id) VALUES ($1,$2,$3,$4,'open',$5) RETURNING *;

-- name: AddTicketMessage :one
INSERT INTO ticket_messages(ticket_id,user_id,admin_id,internal,body) VALUES ($1,$2,$3,$4,$5) RETURNING *;

-- name: LockUserTicket :one
SELECT * FROM tickets WHERE id=$1 AND user_id=$2 FOR UPDATE;

-- name: LockTicket :one
SELECT * FROM tickets WHERE id=$1 FOR UPDATE;

-- name: FindTicket :one
SELECT * FROM tickets WHERE id=$1;

-- name: SetTicketState :exec
UPDATE tickets SET state=$2,updated_at=clock_timestamp(),
closed_at=CASE WHEN $2='closed' THEN clock_timestamp() ELSE NULL END WHERE id=$1;

-- name: TouchTicket :exec
UPDATE tickets SET updated_at=clock_timestamp() WHERE id=$1;

-- name: AssignTicket :exec
UPDATE tickets SET assignee_id=$2,updated_at=clock_timestamp() WHERE id=$1;

-- name: UserTickets :many
SELECT * FROM tickets WHERE user_id=$1 AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid)
ORDER BY id DESC LIMIT 50;

-- name: AdminTickets :many
SELECT * FROM tickets
WHERE (sqlc.narg(state)::text IS NULL OR state=sqlc.narg(state)::text)
AND (sqlc.narg(assignee)::uuid IS NULL OR assignee_id=sqlc.narg(assignee)::uuid)
AND (sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid)
ORDER BY id DESC LIMIT 50;

-- name: TicketMessages :many
SELECT * FROM ticket_messages WHERE ticket_id=$1 AND (sqlc.arg(staff)::boolean OR NOT internal) ORDER BY id LIMIT 500;

-- name: TicketAttachments :many
SELECT a.id,a.created_at,a.message_id,a.size_bytes,a.media_type,a.filename FROM attachments a
JOIN ticket_messages m ON m.id=a.message_id WHERE m.ticket_id=$1 AND (sqlc.arg(staff)::boolean OR NOT m.internal) ORDER BY a.id;

-- name: LockMessage :one
SELECT m.*,clock_timestamp()-m.created_at<interval '30 minutes' AS fresh,
(SELECT count(*) FROM attachments a WHERE a.message_id=m.id)::bigint AS attached
FROM ticket_messages m WHERE m.id=$1 AND m.ticket_id=$2 FOR UPDATE OF m;

-- name: AddAttachment :one
INSERT INTO attachments(message_id,object_key,size_bytes,media_type,filename,sha256) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id;

-- name: FindAttachment :one
SELECT a.*,m.internal,t.user_id AS owner_id FROM attachments a JOIN ticket_messages m ON m.id=a.message_id
JOIN tickets t ON t.id=m.ticket_id WHERE a.id=$1 AND t.id=sqlc.arg(ticket_id);

-- name: AddAnnouncement :one
INSERT INTO announcements(admin_id,title,body,pinned) VALUES ($1,$2,$3,$4) RETURNING id;

-- name: LockAnnouncement :one
SELECT * FROM announcements WHERE id=$1 FOR UPDATE;

-- name: PublishAnnouncement :exec
UPDATE announcements SET published_at=clock_timestamp(),expires_at=sqlc.narg(expires_at) WHERE id=$1;

-- name: WithdrawAnnouncement :execrows
UPDATE announcements SET expires_at=clock_timestamp()
WHERE id=$1 AND published_at IS NOT NULL AND (expires_at IS NULL OR expires_at>clock_timestamp());

-- name: AdminAnnouncements :many
SELECT * FROM announcements WHERE sqlc.narg(cursor_id)::uuid IS NULL OR id<sqlc.narg(cursor_id)::uuid ORDER BY id DESC LIMIT 50;

-- name: LiveAnnouncements :many
SELECT id,title,body,pinned,published_at,expires_at FROM announcements
WHERE published_at IS NOT NULL AND published_at<=now() AND (expires_at IS NULL OR expires_at>now())
ORDER BY pinned DESC,published_at DESC LIMIT 50;

-- name: UpsertTemplate :one
INSERT INTO notification_templates(event,locale,channel,subject,body) VALUES ($1,$2,$3,$4,$5)
ON CONFLICT (event,locale,channel) DO UPDATE SET subject=EXCLUDED.subject,body=EXCLUDED.body,updated_at=clock_timestamp()
RETURNING id;

-- name: Templates :many
SELECT * FROM notification_templates ORDER BY event,locale,channel LIMIT 500;

-- name: EventTemplates :many
SELECT * FROM notification_templates WHERE event=$1 AND locale=$2 ORDER BY channel;

-- name: AddNotification :one
INSERT INTO notifications(user_id,template_id,dedup_key,payload,state,channel,sent_at,next_attempt_at)
VALUES ($1,$2,$3,$4,$5,$6,CASE WHEN $5='sent' THEN clock_timestamp() END,CASE WHEN $5='pending' THEN clock_timestamp() END)
ON CONFLICT (dedup_key) DO NOTHING RETURNING id;

-- name: LockDueNotification :one
SELECT n.id,n.payload,n.channel,t.subject,t.body,u.email,u.status AS user_status,
(SELECT count(*) FROM delivery_attempts d WHERE d.notification_id=n.id)::bigint AS attempts
FROM notifications n JOIN notification_templates t ON t.id=n.template_id LEFT JOIN users u ON u.id=n.user_id
WHERE n.state='pending' AND n.channel<>'inbox' AND n.next_attempt_at<=now()
ORDER BY n.next_attempt_at,n.id LIMIT 1 FOR UPDATE OF n SKIP LOCKED;

-- name: Reschedule :exec
UPDATE notifications SET next_attempt_at=clock_timestamp()+make_interval(secs=>sqlc.arg(delay)::double precision) WHERE id=$1;

-- name: AddDeliveryAttempt :exec
INSERT INTO delivery_attempts(notification_id,attempt,error_code) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING;

-- name: FinishNotification :exec
UPDATE notifications SET state=$2,next_attempt_at=NULL,sent_at=CASE WHEN $2='sent' THEN clock_timestamp() END WHERE id=$1;

-- name: Inbox :many
SELECT n.id,n.created_at,n.payload,n.read_at,t.event,t.subject,t.body FROM notifications n
JOIN notification_templates t ON t.id=n.template_id
WHERE n.user_id=$1 AND n.channel='inbox' AND (sqlc.narg(cursor_id)::uuid IS NULL OR n.id<sqlc.narg(cursor_id)::uuid)
ORDER BY n.id DESC LIMIT 50;

-- name: UnreadCount :one
SELECT count(*)::bigint FROM notifications WHERE user_id=$1 AND channel='inbox' AND read_at IS NULL;

-- name: MarkRead :execrows
UPDATE notifications SET read_at=coalesce(read_at,clock_timestamp()) WHERE id=$1 AND user_id=$2 AND channel='inbox';

-- name: Deliveries :many
SELECT n.id,n.created_at,n.user_id,n.channel,n.state,n.sent_at,t.event,
(SELECT count(*) FROM delivery_attempts d WHERE d.notification_id=n.id)::bigint AS attempts,
(SELECT d.error_code FROM delivery_attempts d WHERE d.notification_id=n.id ORDER BY d.attempt DESC LIMIT 1) AS last_error
FROM notifications n JOIN notification_templates t ON t.id=n.template_id
WHERE n.channel<>'inbox' AND (sqlc.narg(state)::text IS NULL OR n.state=sqlc.narg(state)::text)
AND (sqlc.narg(cursor_id)::uuid IS NULL OR n.id<sqlc.narg(cursor_id)::uuid) ORDER BY n.id DESC LIMIT 50;

-- name: MarkAllRead :exec
UPDATE notifications SET read_at=statement_timestamp() WHERE user_id=$1 AND channel='inbox' AND read_at IS NULL;
