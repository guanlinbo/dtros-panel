-- +goose Up
ALTER TABLE tickets
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN closed_at TIMESTAMPTZ,
    ADD CONSTRAINT ticket_text CHECK (length(subject) BETWEEN 1 AND 120 AND length(category) BETWEEN 1 AND 32),
    ADD CONSTRAINT ticket_closed CHECK ((state = 'closed') = (closed_at IS NOT NULL));
CREATE INDEX ticket_queue ON tickets(state, updated_at DESC, id);
CREATE INDEX open_tickets ON tickets(user_id) WHERE state <> 'closed';

ALTER TABLE ticket_messages ADD CONSTRAINT message_body CHECK (length(body) BETWEEN 1 AND 10000);

ALTER TABLE attachments
    ADD COLUMN filename TEXT NOT NULL DEFAULT 'file' CHECK (filename ~ '^[A-Za-z0-9._-]{1,100}$'),
    ADD COLUMN sha256 BYTEA NOT NULL DEFAULT '\x' ,
    ADD CONSTRAINT attachment_size CHECK (size_bytes BETWEEN 1 AND 5242880),
    ADD CONSTRAINT attachment_type CHECK (media_type IN ('image/png','image/jpeg','image/gif','image/webp','application/pdf','text/plain'));
ALTER TABLE attachments ALTER COLUMN filename DROP DEFAULT, ALTER COLUMN sha256 DROP DEFAULT,
    ADD CONSTRAINT attachment_digest CHECK (length(sha256) = 32);
CREATE INDEX message_attachments ON attachments(message_id, id);

ALTER TABLE announcements
    ADD COLUMN pinned BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT announcement_text CHECK (length(title) BETWEEN 1 AND 120 AND length(body) BETWEEN 1 AND 20000);
CREATE INDEX live_announcements ON announcements(published_at DESC) WHERE published_at IS NOT NULL;

ALTER TABLE notification_templates
    ADD COLUMN subject TEXT NOT NULL DEFAULT '' CHECK (length(subject) <= 200),
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD CONSTRAINT template_text CHECK (length(body) BETWEEN 1 AND 20000 AND event ~ '^[a-z]+(\.[a-z_]+)+$' AND locale ~ '^[a-z]{2}(-[A-Z]{2})?$');

ALTER TABLE notifications
    ADD COLUMN channel TEXT NOT NULL DEFAULT 'inbox' CHECK (channel IN ('email', 'telegram', 'webhook', 'inbox')),
    ADD COLUMN sent_at TIMESTAMPTZ,
    ADD COLUMN next_attempt_at TIMESTAMPTZ;
ALTER TABLE notifications ALTER COLUMN channel DROP DEFAULT;
CREATE INDEX due_notifications ON notifications(next_attempt_at, id) WHERE state = 'pending' AND channel <> 'inbox';
CREATE INDEX user_inbox ON notifications(user_id, id DESC) WHERE channel = 'inbox';
CREATE INDEX delivery_page ON delivery_attempts(notification_id, attempt);

INSERT INTO permissions(code) VALUES ('support.manage'),('content.manage') ON CONFLICT DO NOTHING;
INSERT INTO role_permissions(role_id,permission_id)
SELECT r.id,p.id FROM roles r CROSS JOIN permissions p
WHERE r.name='owner' AND p.code IN ('support.manage','content.manage') ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission_id IN (SELECT id FROM permissions WHERE code IN ('support.manage','content.manage'));
DELETE FROM permissions WHERE code IN ('support.manage','content.manage');
DROP INDEX due_notifications, delivery_page, user_inbox, live_announcements, message_attachments, open_tickets, ticket_queue;
ALTER TABLE notifications DROP COLUMN next_attempt_at, DROP COLUMN sent_at, DROP COLUMN channel;
ALTER TABLE notification_templates DROP CONSTRAINT template_text, DROP COLUMN updated_at, DROP COLUMN subject;
ALTER TABLE announcements DROP CONSTRAINT announcement_text, DROP COLUMN pinned;
ALTER TABLE attachments DROP CONSTRAINT attachment_digest, DROP CONSTRAINT attachment_type, DROP CONSTRAINT attachment_size, DROP COLUMN sha256, DROP COLUMN filename;
ALTER TABLE ticket_messages DROP CONSTRAINT message_body;
ALTER TABLE tickets DROP CONSTRAINT ticket_closed, DROP CONSTRAINT ticket_text, DROP COLUMN closed_at, DROP COLUMN updated_at;
