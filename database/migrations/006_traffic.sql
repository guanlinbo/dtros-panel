-- +goose Up
CREATE TABLE traffic_periods (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    subscription_id UUID NOT NULL REFERENCES subscriptions(id),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ,
    quota_bytes BIGINT NOT NULL CHECK (quota_bytes >= 0),
    bonus_bytes BIGINT NOT NULL DEFAULT 0 CHECK (bonus_bytes >= 0),
    used_bytes BIGINT NOT NULL DEFAULT 0 CHECK (used_bytes >= 0),
    CHECK (ends_at > starts_at),
    UNIQUE (subscription_id, starts_at),
    UNIQUE (id, subscription_id)
);
CREATE UNIQUE INDEX ON traffic_periods (subscription_id) WHERE ends_at IS NULL;

CREATE TABLE traffic_reports (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    node_id UUID NOT NULL REFERENCES nodes(id),
    subscription_id UUID NOT NULL REFERENCES subscriptions(id),
    epoch UUID NOT NULL,
    sequence BIGINT NOT NULL CHECK (sequence >= 0),
    measured_at TIMESTAMPTZ NOT NULL,
    upload_total BIGINT NOT NULL CHECK (upload_total >= 0),
    download_total BIGINT NOT NULL CHECK (download_total >= 0),
    UNIQUE (node_id, subscription_id, epoch, sequence),
    UNIQUE (id, subscription_id)
);

CREATE TABLE traffic_usage (
    id UUID NOT NULL DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    report_id UUID NOT NULL,
    subscription_id UUID NOT NULL REFERENCES subscriptions(id),
    period_id UUID NOT NULL,
    measured_at TIMESTAMPTZ NOT NULL,
    upload_bytes BIGINT NOT NULL CHECK (upload_bytes >= 0),
    download_bytes BIGINT NOT NULL CHECK (download_bytes >= 0),
    multiplier_bps BIGINT NOT NULL CHECK (multiplier_bps >= 0),
    charged_bytes BIGINT NOT NULL CHECK (charged_bytes >= 0),
    FOREIGN KEY (report_id, subscription_id) REFERENCES traffic_reports(id, subscription_id),
    FOREIGN KEY (period_id, subscription_id) REFERENCES traffic_periods(id, subscription_id),
    PRIMARY KEY (measured_at, id),
    UNIQUE (measured_at, report_id, period_id)
) PARTITION BY RANGE (measured_at);
CREATE INDEX ON traffic_usage (subscription_id, measured_at);

CREATE TABLE traffic_rollups (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    subscription_id UUID NOT NULL REFERENCES subscriptions(id),
    node_id UUID NOT NULL REFERENCES nodes(id),
    grain TEXT NOT NULL CHECK (grain IN ('hour', 'day', 'month')),
    bucket TIMESTAMPTZ NOT NULL,
    upload_bytes BIGINT NOT NULL CHECK (upload_bytes >= 0),
    download_bytes BIGINT NOT NULL CHECK (download_bytes >= 0),
    charged_bytes BIGINT NOT NULL CHECK (charged_bytes >= 0),
    UNIQUE (subscription_id, node_id, grain, bucket)
);
CREATE INDEX ON traffic_rollups (node_id, grain, bucket);

-- +goose StatementBegin
DO $$
DECLARE
    start_utc TIMESTAMPTZ := date_trunc('month', now(), 'UTC');
BEGIN
    SET LOCAL TIME ZONE 'UTC';
    FOR offset_month IN 0..1 LOOP
        EXECUTE format('CREATE TABLE %I PARTITION OF traffic_usage FOR VALUES FROM (%L) TO (%L)',
          'traffic_usage_' || to_char(start_utc, 'YYYYMM'), start_utc, start_utc + interval '1 month');
        start_utc := start_utc + interval '1 month';
    END LOOP;
END;
$$;
-- +goose StatementEnd
CREATE TABLE traffic_usage_default PARTITION OF traffic_usage DEFAULT;

-- +goose Down
DROP TABLE traffic_rollups;
DROP TABLE traffic_usage;
DROP TABLE traffic_reports;
DROP TABLE traffic_periods;
