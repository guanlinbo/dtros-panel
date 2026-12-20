-- +goose Up
CREATE TABLE routing_policies (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    name TEXT NOT NULL UNIQUE,
    scope TEXT NOT NULL CHECK (scope IN ('global', 'group', 'node', 'plan', 'subscription')),
    group_id UUID REFERENCES node_groups(id),
    node_id UUID REFERENCES nodes(id),
    version_id UUID REFERENCES plan_versions(id),
    subscription_id UUID REFERENCES subscriptions(id),
    active_revision BIGINT,
    CHECK ((scope = 'group') = (group_id IS NOT NULL) AND (scope = 'node') = (node_id IS NOT NULL) AND (scope = 'plan') = (version_id IS NOT NULL) AND (scope = 'subscription') = (subscription_id IS NOT NULL))
);

CREATE TABLE routing_versions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    policy_id UUID NOT NULL REFERENCES routing_policies(id),
    revision BIGINT NOT NULL CHECK (revision > 0),
    default_action TEXT NOT NULL CHECK (default_action IN ('allow', 'deny')),
    published_at TIMESTAMPTZ,
    digest BYTEA,
    admin_id UUID NOT NULL REFERENCES admins(id),
    UNIQUE (policy_id, revision),
    CHECK ((published_at IS NULL) = (digest IS NULL) AND octet_length(digest) = 32)
);

CREATE TABLE routing_rules (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    routing_version_id UUID NOT NULL REFERENCES routing_versions(id),
    priority BIGINT NOT NULL CHECK (priority >= 0),
    action TEXT NOT NULL CHECK (action IN ('allow', 'deny')),
    kind TEXT NOT NULL CHECK (kind IN ('domain', 'suffix', 'network', 'country')),
    domain TEXT,
    network cidr,
    country TEXT CHECK (country ~ '^[A-Z]{2}$'),
    UNIQUE (routing_version_id, priority),
    CHECK ((kind IN ('domain','suffix')) = (domain IS NOT NULL) AND (kind = 'network') = (network IS NOT NULL) AND (kind = 'country') = (country IS NOT NULL)),
    CHECK (length(domain) <= 253 AND domain ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?([.][a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$')
);

CREATE TABLE routing_receipts (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    node_id UUID NOT NULL REFERENCES nodes(id),
    routing_version_id UUID NOT NULL REFERENCES routing_versions(id),
    state TEXT NOT NULL CHECK (state IN ('applied', 'failed', 'removed')),
    digest BYTEA,
    error_code TEXT,
    CHECK (state <> 'applied' OR (digest IS NOT NULL AND octet_length(digest) = 32))
);
CREATE INDEX ON routing_receipts (node_id, routing_version_id, id);

ALTER TABLE routing_policies ADD CONSTRAINT active_snapshot
    FOREIGN KEY (id, active_revision) REFERENCES routing_versions(policy_id, revision);

-- +goose StatementBegin
CREATE FUNCTION protect_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    published TIMESTAMPTZ;
BEGIN
    IF TG_TABLE_NAME = 'routing_policies' THEN
        IF NEW.active_revision IS NOT NULL AND NOT EXISTS (
            SELECT FROM routing_versions WHERE policy_id = NEW.id
            AND revision = NEW.active_revision AND published_at IS NOT NULL
        ) THEN
            RAISE EXCEPTION 'unpublished revision' USING ERRCODE = '23514';
        END IF;
    ELSIF TG_TABLE_NAME = 'routing_versions' THEN
        published := OLD.published_at;
    ELSE
        IF TG_OP = 'UPDATE' AND NEW.routing_version_id <> OLD.routing_version_id THEN
            RAISE EXCEPTION 'cannot move rule' USING ERRCODE = '23514';
        END IF;
        -- 与发布更新串行，避免发布后仍写入并发草稿。
        SELECT published_at INTO published FROM routing_versions
        WHERE id = CASE WHEN TG_OP = 'DELETE' THEN OLD.routing_version_id ELSE NEW.routing_version_id END
        FOR UPDATE;
    END IF;
    IF published IS NOT NULL THEN
        RAISE EXCEPTION 'published snapshot is immutable' USING ERRCODE = '23514';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER guard_active BEFORE INSERT OR UPDATE ON routing_policies FOR EACH ROW EXECUTE FUNCTION protect_snapshot();
CREATE TRIGGER freeze_snapshot BEFORE UPDATE OR DELETE ON routing_versions FOR EACH ROW EXECUTE FUNCTION protect_snapshot();
CREATE TRIGGER freeze_rules BEFORE INSERT OR UPDATE OR DELETE ON routing_rules FOR EACH ROW EXECUTE FUNCTION protect_snapshot();
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON routing_receipts FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

-- +goose Down
ALTER TABLE routing_policies DROP CONSTRAINT active_snapshot;
DROP TABLE routing_receipts;
DROP TABLE routing_rules;
DROP TABLE routing_versions;
DROP TABLE routing_policies;
DROP FUNCTION protect_snapshot();
