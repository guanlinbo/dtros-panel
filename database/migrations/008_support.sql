-- +goose Up
CREATE TABLE tickets (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID NOT NULL REFERENCES users(id),
    assignee_id UUID REFERENCES admins(id),
    category TEXT NOT NULL,
    subject TEXT NOT NULL,
    priority TEXT NOT NULL CHECK (priority IN ('low', 'normal', 'high')),
    state TEXT NOT NULL CHECK (state IN ('open', 'waiting', 'closed'))
);
CREATE INDEX ON tickets (user_id, id);
CREATE INDEX ON tickets (assignee_id, state, id);

CREATE TABLE ticket_messages (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ticket_id UUID NOT NULL REFERENCES tickets(id),
    user_id UUID REFERENCES users(id),
    admin_id UUID REFERENCES admins(id),
    internal BOOLEAN NOT NULL DEFAULT false,
    body TEXT NOT NULL,
    CHECK (num_nonnulls(user_id, admin_id) = 1 AND (NOT internal OR admin_id IS NOT NULL))
);
CREATE INDEX ON ticket_messages (ticket_id, id);

CREATE TABLE attachments (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    message_id UUID NOT NULL REFERENCES ticket_messages(id),
    object_key TEXT NOT NULL UNIQUE,
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    media_type TEXT NOT NULL
);

CREATE TABLE announcements (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    admin_id UUID NOT NULL REFERENCES admins(id),
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    published_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    CHECK (expires_at > published_at)
);

CREATE TABLE notification_templates (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    event TEXT NOT NULL,
    locale TEXT NOT NULL,
    channel TEXT NOT NULL CHECK (channel IN ('email', 'telegram', 'webhook', 'inbox')),
    body TEXT NOT NULL,
    UNIQUE (event, locale, channel)
);

CREATE TABLE notifications (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID REFERENCES users(id),
    admin_id UUID REFERENCES admins(id),
    template_id UUID NOT NULL REFERENCES notification_templates(id),
    dedup_key TEXT NOT NULL UNIQUE,
    payload JSONB NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('pending', 'sent', 'failed')),
    read_at TIMESTAMPTZ,
    CHECK (num_nonnulls(user_id, admin_id) = 1)
);
CREATE INDEX ON notifications (user_id, id);

CREATE TABLE delivery_attempts (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    notification_id UUID NOT NULL REFERENCES notifications(id),
    attempt BIGINT NOT NULL CHECK (attempt > 0),
    error_code TEXT,
    UNIQUE (notification_id, attempt)
);


-- +goose Down
DROP TABLE delivery_attempts;
DROP TABLE notifications;
DROP TABLE notification_templates;
DROP TABLE announcements;
DROP TABLE attachments;
DROP TABLE ticket_messages;
DROP TABLE tickets;
