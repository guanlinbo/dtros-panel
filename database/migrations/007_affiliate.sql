-- +goose Up
CREATE TABLE invites (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID NOT NULL REFERENCES users(id),
    code TEXT NOT NULL UNIQUE,
    first_bps INTEGER NOT NULL CHECK (first_bps BETWEEN 0 AND 10000),
    renew_bps INTEGER NOT NULL CHECK (renew_bps BETWEEN 0 AND 10000),
    UNIQUE (id, user_id)
);

CREATE TABLE referrals (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    invite_id UUID NOT NULL,
    inviter_id UUID NOT NULL REFERENCES users(id),
    invitee_id UUID NOT NULL UNIQUE REFERENCES users(id),
    FOREIGN KEY (invite_id, inviter_id) REFERENCES invites(id, user_id),
    CHECK (inviter_id <> invitee_id)
);

CREATE TABLE commissions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    referral_id UUID NOT NULL REFERENCES referrals(id),
    order_id UUID NOT NULL UNIQUE REFERENCES orders(id),
    rate_bps INTEGER NOT NULL CHECK (rate_bps BETWEEN 0 AND 10000),
    amount BIGINT NOT NULL CHECK (amount >= 0),
    release_at TIMESTAMPTZ NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('frozen', 'settled', 'reversed'))
);
CREATE INDEX ON commissions (release_at) WHERE state = 'frozen';

CREATE TABLE withdrawals (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID NOT NULL REFERENCES users(id),
    amount BIGINT NOT NULL CHECK (amount > 0),
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    state TEXT NOT NULL CHECK (state IN ('pending', 'approved', 'rejected', 'paid')),
    reviewer_id UUID REFERENCES admins(id),
    request_key TEXT NOT NULL,
    UNIQUE (user_id, request_key)
);


-- +goose Down
DROP TABLE withdrawals;
DROP TABLE commissions;
DROP TABLE referrals;
DROP TABLE invites;
