-- +goose Up
ALTER TABLE users ADD COLUMN last_totp_step BIGINT NOT NULL DEFAULT -1;
ALTER TABLE admins ADD COLUMN last_totp_step BIGINT NOT NULL DEFAULT -1;
ALTER TABLE email_challenges ADD COLUMN user_id UUID REFERENCES users(id);
CREATE UNIQUE INDEX unique_totp ON auth_factors(user_id) WHERE kind='totp';
CREATE INDEX session_admin ON sessions(admin_id,id) WHERE admin_id IS NOT NULL;
CREATE INDEX factor_user ON auth_factors(user_id,kind);
CREATE INDEX admin_login ON login_events(admin_id,id);
CREATE INDEX identity_user ON identities(user_id);
CREATE TABLE auth_challenges (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    digest BYTEA NOT NULL UNIQUE,
    user_id UUID REFERENCES users(id),
    purpose TEXT NOT NULL,
    payload BYTEA NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX ON auth_challenges(expires_at);
CREATE TABLE auth_limits (
    bucket BYTEA PRIMARY KEY,
    hits BIGINT NOT NULL CHECK(hits>0),
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX ON auth_limits(expires_at);
-- +goose Down
DROP TABLE auth_limits, auth_challenges;
DROP INDEX unique_totp, session_admin, factor_user, admin_login, identity_user;
ALTER TABLE email_challenges DROP COLUMN user_id;
ALTER TABLE users DROP COLUMN last_totp_step;
ALTER TABLE admins DROP COLUMN last_totp_step;
