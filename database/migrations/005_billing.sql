-- +goose Up
CREATE TABLE coupons (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    code TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK (kind IN ('fixed', 'percent')),
    value BIGINT NOT NULL CHECK (value > 0),
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    minimum BIGINT NOT NULL DEFAULT 0 CHECK (minimum >= 0),
    plan_id UUID REFERENCES plans(id),
    user_id UUID REFERENCES users(id),
    new_only BOOLEAN NOT NULL DEFAULT false,
    total_limit BIGINT CHECK (total_limit > 0),
    user_limit BIGINT NOT NULL CHECK (user_limit > 0),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    CHECK (starts_at < ends_at AND (kind <> 'percent' OR value <= 10000))
);

CREATE TABLE orders (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    number TEXT NOT NULL UNIQUE,
    user_id UUID NOT NULL REFERENCES users(id),
    kind TEXT NOT NULL CHECK (kind IN ('purchase', 'renew', 'upgrade', 'downgrade', 'deposit', 'pack', 'reset')),
    state TEXT NOT NULL CHECK (state IN ('pending', 'paying', 'paid', 'fulfilling', 'completed', 'cancelled', 'expired', 'refunding', 'refunded', 'failed')),
    version_id UUID REFERENCES plan_versions(id),
    subscription_id UUID,
    subtotal BIGINT NOT NULL CHECK (subtotal >= 0),
    discount BIGINT NOT NULL DEFAULT 0 CHECK (discount >= 0),
    amount BIGINT NOT NULL CHECK (amount >= 0),
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    snapshot JSONB NOT NULL,
    idempotency_key TEXT NOT NULL,
    request_hash BYTEA NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    UNIQUE (user_id, idempotency_key),
    UNIQUE (id, currency),
    UNIQUE (id, user_id),
    FOREIGN KEY (subscription_id, user_id) REFERENCES subscriptions(id, user_id),
    CHECK (amount = subtotal - discount AND expires_at > created_at),
    CHECK ((kind = 'deposit') = (version_id IS NULL) AND (kind IN ('purchase','deposit')) = (subscription_id IS NULL))
);
CREATE INDEX ON orders (expires_at) WHERE state = 'pending';
CREATE INDEX ON orders (user_id, id);

CREATE TABLE order_events (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    order_id UUID NOT NULL REFERENCES orders(id),
    state TEXT NOT NULL,
    admin_id UUID REFERENCES admins(id),
    reason TEXT NOT NULL
);
CREATE INDEX ON order_events (order_id, id);

CREATE TABLE fulfillments (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    order_id UUID NOT NULL UNIQUE REFERENCES orders(id),
    subscription_id UUID REFERENCES subscriptions(id),
    details JSONB NOT NULL
);

CREATE TABLE coupon_uses (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    coupon_id UUID NOT NULL REFERENCES coupons(id),
    order_id UUID NOT NULL UNIQUE REFERENCES orders(id),
    state TEXT NOT NULL CHECK (state IN ('reserved', 'used', 'released'))
);
CREATE INDEX ON coupon_uses (coupon_id, state);

CREATE TABLE payment_channels (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    name TEXT NOT NULL UNIQUE,
    provider TEXT NOT NULL,
    secret_ref TEXT NOT NULL,
    fee_bps INTEGER NOT NULL CHECK (fee_bps BETWEEN 0 AND 10000),
    enabled BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE payments (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    order_id UUID NOT NULL,
    channel_id UUID NOT NULL REFERENCES payment_channels(id),
    external_id TEXT,
    amount BIGINT NOT NULL CHECK (amount >= 0),
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    fee BIGINT NOT NULL CHECK (fee >= 0),
    state TEXT NOT NULL CHECK (state IN ('pending', 'succeeded', 'failed')),
    FOREIGN KEY (order_id, currency) REFERENCES orders(id, currency),
    UNIQUE (channel_id, external_id)
);
CREATE UNIQUE INDEX ON payments (order_id) WHERE state = 'succeeded';

CREATE TABLE payment_events (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    channel_id UUID NOT NULL REFERENCES payment_channels(id),
    event_key TEXT NOT NULL,
    payload_hash BYTEA NOT NULL,
    processed_at TIMESTAMPTZ,
    UNIQUE (channel_id, event_key)
);

CREATE TABLE refunds (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    payment_id UUID NOT NULL REFERENCES payments(id),
    request_key TEXT NOT NULL UNIQUE,
    amount BIGINT NOT NULL CHECK (amount > 0),
    state TEXT NOT NULL CHECK (state IN ('pending', 'succeeded', 'failed'))
);

CREATE TABLE reconciliations (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    payment_id UUID NOT NULL REFERENCES payments(id),
    observed_amount BIGINT NOT NULL CHECK (observed_amount >= 0),
    observed_state TEXT NOT NULL,
    resolved_at TIMESTAMPTZ
);

CREATE TABLE ledger_accounts (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID REFERENCES users(id),
    kind TEXT NOT NULL CHECK (kind IN ('available', 'frozen', 'clearing', 'revenue', 'commission', 'expense')),
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    UNIQUE NULLS NOT DISTINCT (user_id, kind, currency),
    UNIQUE (id, currency)
);

CREATE TABLE ledger_transactions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    posting_xid XID8 NOT NULL DEFAULT pg_current_xact_id(),
    business_key TEXT NOT NULL UNIQUE,
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    order_id UUID REFERENCES orders(id),
    reversal_of UUID REFERENCES ledger_transactions(id),
    reason TEXT NOT NULL,
    UNIQUE (id, currency)
);

CREATE TABLE ledger_entries (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    transaction_id UUID NOT NULL,
    account_id UUID NOT NULL,
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    amount BIGINT NOT NULL,
    CHECK (amount <> 0),
    FOREIGN KEY (transaction_id, currency) REFERENCES ledger_transactions(id, currency),
    FOREIGN KEY (account_id, currency) REFERENCES ledger_accounts(id, currency),
    UNIQUE (transaction_id, account_id)
);
CREATE INDEX ON ledger_entries (account_id, id);

-- +goose StatementBegin
CREATE FUNCTION check_posting() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- 只在凭证提交时检查一次，允许事务内分行记账。
    IF NOT EXISTS (
        SELECT 1 FROM ledger_entries WHERE transaction_id = NEW.id
        HAVING count(*) >= 2 AND sum(amount) = 0
    ) THEN
        RAISE EXCEPTION 'unbalanced transaction' USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER balanced AFTER INSERT ON ledger_transactions
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_posting();

-- +goose StatementBegin
CREATE FUNCTION check_open_posting() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM ledger_transactions WHERE id = NEW.transaction_id
        AND posting_xid = pg_current_xact_id()) THEN
        RAISE EXCEPTION 'posting is closed' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER same_posting BEFORE INSERT ON ledger_entries FOR EACH ROW EXECUTE FUNCTION check_open_posting();
-- +goose StatementBegin
CREATE FUNCTION stamp_posting() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.posting_xid := pg_current_xact_id();
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER stamp BEFORE INSERT ON ledger_transactions FOR EACH ROW EXECUTE FUNCTION stamp_posting();
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON ledger_accounts FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON ledger_transactions FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON ledger_entries FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON order_events FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE ledger_transactions IN ACCESS EXCLUSIVE MODE;
    IF EXISTS (SELECT FROM ledger_transactions) THEN
        RAISE EXCEPTION 'refusing to drop populated ledger';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE ledger_entries;
DROP TABLE ledger_transactions;
DROP TABLE ledger_accounts;
DROP TABLE reconciliations;
DROP TABLE refunds;
DROP TABLE payment_events;
DROP TABLE payments;
DROP TABLE payment_channels;
DROP TABLE coupon_uses;
DROP TABLE fulfillments;
DROP TABLE order_events;
DROP TABLE orders;
DROP TABLE coupons;
DROP FUNCTION check_posting(), check_open_posting(), stamp_posting();
