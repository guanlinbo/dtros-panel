-- +goose Up
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    email TEXT NOT NULL UNIQUE,
    password_hash TEXT,
    status TEXT NOT NULL CHECK (status IN ('pending', 'active', 'banned', 'closed')),
    display_name TEXT,
    verified_at TIMESTAMPTZ,
    closed_at TIMESTAMPTZ,
    CHECK (email = lower(btrim(email)) AND email <> '')
);
CREATE INDEX ON users (status, id);

CREATE TABLE admins (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    email TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    totp_secret BYTEA NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT true,
    CHECK (email = lower(btrim(email)) AND email <> '')
);

CREATE TABLE roles (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE permissions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    code TEXT NOT NULL UNIQUE
);

CREATE TABLE admin_roles (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    admin_id UUID NOT NULL REFERENCES admins(id),
    role_id UUID NOT NULL REFERENCES roles(id),
    UNIQUE (admin_id, role_id)
);

CREATE TABLE role_permissions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    role_id UUID NOT NULL REFERENCES roles(id),
    permission_id UUID NOT NULL REFERENCES permissions(id),
    UNIQUE (role_id, permission_id)
);

CREATE TABLE identities (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID NOT NULL REFERENCES users(id),
    provider TEXT NOT NULL CHECK (provider IN ('google', 'passkey')),
    subject TEXT NOT NULL,
    public_key BYTEA,
    sign_count BIGINT NOT NULL DEFAULT 0 CHECK (sign_count >= 0),
    UNIQUE (provider, subject),
    CHECK (provider <> 'passkey' OR public_key IS NOT NULL)
);

CREATE TABLE auth_factors (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID NOT NULL REFERENCES users(id),
    kind TEXT NOT NULL CHECK (kind IN ('totp', 'recovery')),
    material BYTEA NOT NULL,
    used_at TIMESTAMPTZ
);

CREATE TABLE sessions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID REFERENCES users(id),
    admin_id UUID REFERENCES admins(id),
    device_label TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    CHECK (num_nonnulls(user_id, admin_id) = 1)
);
CREATE INDEX ON sessions (user_id, id);

CREATE TABLE refresh_tokens (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    session_id UUID NOT NULL REFERENCES sessions(id),
    digest BYTEA NOT NULL UNIQUE,
    parent_id UUID UNIQUE REFERENCES refresh_tokens(id),
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ
);
CREATE INDEX ON refresh_tokens (session_id);

CREATE TABLE email_challenges (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    email TEXT NOT NULL,
    purpose TEXT NOT NULL CHECK (purpose IN ('register', 'reset', 'change')),
    digest BYTEA NOT NULL,
    attempts BIGINT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ
);
CREATE INDEX ON email_challenges (email, purpose, id);

CREATE TABLE login_events (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID REFERENCES users(id),
    admin_id UUID REFERENCES admins(id),
    source inet NOT NULL,
    success BOOLEAN NOT NULL,
    CHECK (num_nonnulls(user_id, admin_id) <= 1)
);
CREATE INDEX ON login_events (user_id, id);

CREATE TABLE audit_events (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    admin_id UUID REFERENCES admins(id),
    action TEXT NOT NULL,
    target TEXT NOT NULL,
    request_id TEXT NOT NULL,
    details JSONB NOT NULL
);
CREATE INDEX ON audit_events (admin_id, id);

CREATE TABLE settings (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    key TEXT NOT NULL UNIQUE,
    value JSONB NOT NULL,
    revision BIGINT NOT NULL CHECK (revision > 0)
);

CREATE INDEX ON email_challenges (expires_at);
-- +goose StatementBegin
CREATE FUNCTION forbid_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'immutable relation %', TG_TABLE_NAME USING ERRCODE = '23514';
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON audit_events FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

-- +goose Down
DROP TABLE settings;
DROP TABLE audit_events;
DROP TABLE login_events;
DROP TABLE email_challenges;
DROP TABLE refresh_tokens;
DROP TABLE sessions;
DROP TABLE auth_factors;
DROP TABLE identities;
DROP TABLE role_permissions;
DROP TABLE admin_roles;
DROP TABLE permissions;
DROP TABLE roles;
DROP TABLE admins;
DROP TABLE users;
DROP FUNCTION forbid_mutation();
