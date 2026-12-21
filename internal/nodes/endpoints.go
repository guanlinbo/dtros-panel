package nodes

import (
	"context"
	"encoding/base64"
	"net/netip"
	"regexp"

	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

// Endpoint 是节点上报的单个对外协议端点，只含客户端所需的公开参数。
type Endpoint struct {
	Protocol         string `json:"protocol"`
	Port             int32  `json:"port"`
	ServerName       string `json:"server_name"`
	RealityPublicKey string `json:"reality_public_key"`
	RealityShortID   string `json:"reality_short_id"`
	Flow             string `json:"flow"`
	ObfsPassword     string `json:"obfs_password"`
}

// EndpointReport 为节点端点全集。Host 为空时使用上报请求的来源公网地址。
type EndpointReport struct {
	Host      string     `json:"host"`
	Endpoints []Endpoint `json:"endpoints"`
}

var (
	dnsName   = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	realityID = regexp.MustCompile(`^([0-9a-f]{2}){0,8}$`)
	obfsText  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

// PublicAddr 判断地址能否作为客户端连接地址：全局单播且非私有、回环、链路本地或文档地址。
func PublicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && !netip.MustParsePrefix("198.18.0.0/15").Contains(ip) &&
		!netip.MustParsePrefix("2001:db8::/32").Contains(ip)
}

func clientHost(v string) (string, bool) {
	if ip, err := netip.ParseAddr(v); err == nil {
		return ip.Unmap().String(), PublicAddr(ip)
	}
	return v, dnsName.MatchString(v) && len(v) <= 253
}

// sniValue 要求 SNI 为域名。证书须由公共 CA 按域名签发，不接受 IP 证书。
func sniValue(v string) bool { return dnsName.MatchString(v) && len(v) <= 253 }

// endpointRow 校验单个端点并转为入库参数。
func endpointRow(node ID, host string, e Endpoint) (db.AddNodeEndpointParams, bool) {
	row := db.AddNodeEndpointParams{NodeID: node, Protocol: e.Protocol, Host: host, Port: e.Port, ServerName: e.ServerName, Flow: e.Flow, ObfsPassword: e.ObfsPassword}
	if e.Port < 1 || e.Port > 65535 || !sniValue(e.ServerName) {
		return row, false
	}
	reality := e.RealityPublicKey != "" || e.RealityShortID != ""
	switch e.Protocol {
	case "vless_reality":
		key, err := base64.RawURLEncoding.Strict().DecodeString(e.RealityPublicKey)
		if err != nil || len(key) != 32 || !realityID.MatchString(e.RealityShortID) || e.ObfsPassword != "" ||
			(e.Flow != "" && e.Flow != "xtls-rprx-vision") || !dnsName.MatchString(e.ServerName) {
			return row, false
		}
		row.RealityPublicKey = pgtype.Text{String: e.RealityPublicKey, Valid: true}
		row.RealityShortID = pgtype.Text{String: e.RealityShortID, Valid: true}
	case "hysteria2":
		if reality || e.Flow != "" || (e.ObfsPassword != "" && !obfsText.MatchString(e.ObfsPassword)) {
			return row, false
		}
	case "anytls", "trojan":
		if reality || e.Flow != "" || e.ObfsPassword != "" {
			return row, false
		}
	default:
		return row, false
	}
	return row, true
}

// ReportEndpoints 在一个事务中整体替换节点端点。source 为上报请求来源地址，节点未声明 Host 时使用。
func (s *Service) ReportEndpoints(ctx context.Context, n db.Node, source netip.Addr, r EndpointReport) error {
	if len(r.Endpoints) == 0 || len(r.Endpoints) > 4 {
		return auth.Invalid
	}
	host, ok := source.Unmap().String(), PublicAddr(source)
	if r.Host != "" {
		host, ok = clientHost(r.Host)
	}
	if !ok {
		return auth.Invalid
	}
	rows := make([]db.AddNodeEndpointParams, 0, len(r.Endpoints))
	seen := map[string]bool{}
	for _, e := range r.Endpoints {
		row, valid := endpointRow(n.ID, host, e)
		if !valid || seen[e.Protocol] {
			return auth.Invalid
		}
		seen[e.Protocol] = true
		rows = append(rows, row)
	}
	return s.tx(ctx, func(q *db.Queries) error {
		if _, err := q.LockNode(ctx, n.ID); err != nil {
			return missing(err)
		}
		if err := q.DropNodeEndpoints(ctx, n.ID); err != nil {
			return err
		}
		for _, row := range rows {
			if err := q.AddNodeEndpoint(ctx, row); err != nil {
				return err
			}
		}
		return nil
	})
}
