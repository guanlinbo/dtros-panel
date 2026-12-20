-- +goose Up
CREATE TABLE node_groups (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE nodes (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    name TEXT NOT NULL UNIQUE,
    region TEXT NOT NULL CHECK (region ~ '^[A-Z]{2}$'),
    tags text[] NOT NULL,
    endpoint TEXT NOT NULL,
    api_version BIGINT NOT NULL CHECK (api_version > 0),
    status TEXT NOT NULL CHECK (status IN ('offline', 'online', 'maintenance')),
    multiplier_bps BIGINT NOT NULL DEFAULT 10000 CHECK (multiplier_bps >= 0),
    last_seen_at TIMESTAMPTZ
);
CREATE INDEX ON nodes (status, last_seen_at);

CREATE TABLE node_members (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    node_id UUID NOT NULL REFERENCES nodes(id),
    group_id UUID NOT NULL REFERENCES node_groups(id),
    UNIQUE (node_id, group_id)
);

CREATE TABLE node_credentials (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    node_id UUID NOT NULL REFERENCES nodes(id),
    digest BYTEA NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);

CREATE TABLE node_samples (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    node_id UUID NOT NULL REFERENCES nodes(id),
    load_bps INTEGER NOT NULL CHECK (load_bps BETWEEN 0 AND 10000),
    connections BIGINT NOT NULL CHECK (connections >= 0)
);
CREATE INDEX ON node_samples (node_id, created_at);

CREATE TABLE plans (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    name TEXT NOT NULL,
    public BOOLEAN NOT NULL DEFAULT false,
    sort_weight BIGINT NOT NULL DEFAULT 0,
    stock BIGINT CHECK (stock >= 0)
);

CREATE TABLE plan_versions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    plan_id UUID NOT NULL REFERENCES plans(id),
    revision BIGINT NOT NULL CHECK (revision > 0),
    description TEXT NOT NULL,
    period TEXT NOT NULL CHECK (period IN ('month', 'day', 'unlimited', 'pack', 'trial')),
    period_count BIGINT NOT NULL CHECK (period_count >= 0),
    price BIGINT NOT NULL CHECK (price >= 0),
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    quota_bytes BIGINT NOT NULL CHECK (quota_bytes >= 0),
    device_limit BIGINT NOT NULL CHECK (device_limit > 0),
    rate_bps BIGINT NOT NULL CHECK (rate_bps >= 0),
    renewable BOOLEAN NOT NULL,
    upgradable BOOLEAN NOT NULL,
    reset_rule TEXT NOT NULL CHECK (reset_rule IN ('none', 'calendar_month', 'anniversary')),
    UNIQUE (plan_id, revision),
    CHECK ((period IN ('unlimited','pack')) = (period_count = 0)),
    CHECK (period <> 'trial' OR price = 0)
);

CREATE TABLE plan_groups (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    version_id UUID NOT NULL REFERENCES plan_versions(id),
    group_id UUID NOT NULL REFERENCES node_groups(id),
    UNIQUE (version_id, group_id)
);

CREATE TABLE subscriptions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID NOT NULL REFERENCES users(id),
    version_id UUID NOT NULL REFERENCES plan_versions(id),
    state TEXT NOT NULL CHECK (state IN ('pending', 'active', 'paused', 'expired', 'revoked')),
    starts_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ,
    auto_renew BOOLEAN NOT NULL DEFAULT false,
    UNIQUE (id, user_id),
    CHECK (expires_at IS NULL OR expires_at > starts_at)
);
CREATE INDEX ON subscriptions (user_id, id);
CREATE INDEX ON subscriptions (expires_at) WHERE state = 'active';

CREATE TABLE subscription_events (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    subscription_id UUID NOT NULL REFERENCES subscriptions(id),
    version_id UUID NOT NULL REFERENCES plan_versions(id),
    state TEXT NOT NULL CHECK (state IN ('pending', 'active', 'paused', 'expired', 'revoked')),
    reason TEXT NOT NULL
);
CREATE INDEX ON subscription_events (subscription_id, id);

CREATE TABLE subscription_keys (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    subscription_id UUID NOT NULL REFERENCES subscriptions(id),
    digest BYTEA NOT NULL UNIQUE,
    revoked_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX ON subscription_keys (subscription_id) WHERE revoked_at IS NULL;

CREATE TABLE devices (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    subscription_id UUID NOT NULL REFERENCES subscriptions(id),
    fingerprint BYTEA NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    UNIQUE (subscription_id, fingerprint)
);

CREATE TABLE subscription_access (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    key_id UUID NOT NULL REFERENCES subscription_keys(id),
    device_id UUID REFERENCES devices(id),
    format TEXT NOT NULL,
    success BOOLEAN NOT NULL
);
CREATE INDEX ON subscription_access (key_id, id);

CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON plan_versions FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON plan_groups FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON subscription_events FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

-- +goose Down
DROP TABLE subscription_access;
DROP TABLE devices;
DROP TABLE subscription_keys;
DROP TABLE subscription_events;
DROP TABLE subscriptions;
DROP TABLE plan_groups;
DROP TABLE plan_versions;
DROP TABLE plans;
DROP TABLE node_samples;
DROP TABLE node_credentials;
DROP TABLE node_members;
DROP TABLE nodes;
DROP TABLE node_groups;
