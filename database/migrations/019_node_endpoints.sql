-- +goose Up
-- 节点自报的对外协议端点，只含客户端所需的公开参数。REALITY 私钥与证书私钥不出节点。
-- 证书一律由公共 CA 签发，客户端按 SNI 正常校验，不存证书指纹。
CREATE TABLE node_endpoints (
    node_id UUID NOT NULL REFERENCES nodes(id),
    protocol TEXT NOT NULL CHECK (protocol IN ('vless_reality', 'hysteria2', 'anytls', 'trojan')),
    host TEXT NOT NULL CHECK (host ~ '^[A-Za-z0-9.:-]{1,253}$'),
    port INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    server_name TEXT NOT NULL CHECK (server_name ~ '^[A-Za-z0-9.:-]{1,253}$'),
    reality_public_key TEXT CHECK (reality_public_key ~ '^[A-Za-z0-9_-]{43}$'),
    reality_short_id TEXT CHECK (reality_short_id ~ '^([0-9a-f]{2}){0,8}$'),
    flow TEXT NOT NULL DEFAULT '' CHECK (flow IN ('', 'xtls-rprx-vision')),
    obfs_password TEXT NOT NULL DEFAULT '' CHECK (length(obfs_password) <= 128),
    reported_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, protocol),
    CONSTRAINT endpoint_reality CHECK ((protocol = 'vless_reality') = (reality_public_key IS NOT NULL AND reality_short_id IS NOT NULL)),
    CONSTRAINT endpoint_flow CHECK (flow = '' OR protocol = 'vless_reality'),
    CONSTRAINT endpoint_obfs CHECK (obfs_password = '' OR protocol = 'hysteria2')
);

-- +goose Down
DROP TABLE node_endpoints;
