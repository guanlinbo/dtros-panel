package subscription

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/platform/keys"
	"dtros.panel/backend/internal/protocol"
)

// 导入地址只能用于指定设备的配置拉取，原始密钥不进入地址或存储。
const importPurpose = "subscription-import/v1"

// formats 为可下载的客户端配置格式。
var formats = []string{"clash", "sing-box", "surge", "links"}

// ImportLink 中 Available 为可导出的代理项数，Formats 按客户端格式给出可导出项数：Surge 只能表达 Trojan，
// 节点未开启 Trojan 时为 0，前端据此提示而不是让下载返回 503。
type ImportLink struct {
	Token     string         `json:"token"`
	Available int            `json:"available"`
	Formats   map[string]int `json:"formats"`
}

// formatCounts 统计各格式可导出的代理项数。
func formatCounts(servers []server) map[string]int {
	out := make(map[string]int, len(formats))
	for _, f := range formats {
		out[f] = len(supported(servers, f))
	}
	return out
}

type Profile struct {
	ContentType string
	Filename    string
	Body        []byte
}

func (s *Service) WithImports(ring *keys.Ring) *Service {
	copyService := *s
	copyService.imports = ring
	return &copyService
}

func (s *Service) ImportLink(ctx context.Context, user, sub ID, device string) (ImportLink, error) {
	if s.imports == nil || s.credential == nil {
		return ImportLink{}, auth.Unavailable
	}
	var id ID
	if id.Scan(device) != nil || !id.Valid || id.String() != device {
		return ImportLink{}, auth.Invalid
	}
	source, err := s.q.ImportSource(ctx, db.ImportSourceParams{ID: sub, UserID: user})
	if err != nil {
		return ImportLink{}, missing(err)
	}
	list, err := s.q.VisibleNodes(ctx, source.VersionID)
	if err != nil {
		return ImportLink{}, err
	}
	endpoints, err := s.q.VisibleEndpoints(ctx, source.VersionID)
	if err != nil {
		return ImportLink{}, err
	}
	sealed, err := s.imports.Seal(importPurpose, append(source.Digest, id.Bytes[:]...))
	if err != nil {
		return ImportLink{}, err
	}
	servers := compatible(list, endpoints)
	return ImportLink{base64.RawURLEncoding.EncodeToString(sealed), len(servers), formatCounts(servers)}, nil
}

func (s *Service) Profile(ctx context.Context, token, format string) (Profile, error) {
	if s.imports == nil || s.credential == nil {
		return Profile{}, auth.Unavailable
	}
	if !slices.Contains(formats, format) {
		return Profile{}, auth.Invalid
	}
	if len(token) > 160 {
		return Profile{}, auth.Denied
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil {
		return Profile{}, auth.Denied
	}
	plain, err := s.imports.Open(importPurpose, data)
	if err != nil || len(plain) != 48 {
		return Profile{}, auth.Denied
	}
	device := ID{Bytes: [16]byte(plain[32:]), Valid: true}
	feed, err := s.fetch(ctx, plain[:32], device.String(), format)
	if err != nil {
		return Profile{}, err
	}
	profile, ok := Export(feed.Nodes, feed.Endpoints, feed.Credential, format)
	if !ok {
		return Profile{}, auth.Unavailable
	}
	return profile, nil
}

// server 是一个可导出的客户端代理项。证书均由公共 CA 签发，客户端按 ServerName 正常校验，绝不跳过校验。
// Export 按客户端格式生成配置。没有该格式能表达的代理项时返回 false。
func Export(list []db.VisibleNodesRow, endpoints []db.VisibleEndpointsRow, credential, format string) (Profile, bool) {
	servers := supported(compatible(list, endpoints), format)
	if len(servers) == 0 {
		return Profile{}, false
	}
	return renderProfile(servers, credential, format), true
}

type server struct {
	Name, Host, Protocol, ServerName string
	Port                             int
	PublicKey, ShortID, Flow, Obfs   string
}

var protocolLabel = map[string]string{"vless_reality": "REALITY", "hysteria2": "HY2", "anytls": "AnyTLS", "trojan": "Trojan"}

func displayName(index int, node, label string) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r >= '一' && r <= '鿿' {
			return r
		}
		return ' '
	}, node))
	if label != "" {
		name += " " + label
	}
	return fmt.Sprintf("%02d %s", index, name)
}

// compatible 生成可导出的代理项。节点已上报端点时按 REALITY、HY2、AnyTLS、Trojan 顺序逐个导出，
// 否则只接收明确的 Trojan TLS 地址。禁止把端点中的用户名、路径或控制字符拼入配置。
func compatible(nodes []db.VisibleNodesRow, endpoints []db.VisibleEndpointsRow) []server {
	byNode := make(map[ID][]db.VisibleEndpointsRow)
	for _, e := range endpoints {
		byNode[e.NodeID] = append(byNode[e.NodeID], e)
	}
	var result []server
	for _, node := range nodes {
		if list := byNode[node.ID]; len(list) > 0 {
			for _, e := range list {
				if !validHost(e.Host) || !validHost(e.ServerName) || protocolLabel[e.Protocol] == "" {
					continue
				}
				result = append(result, server{Name: displayName(len(result)+1, node.Name, protocolLabel[e.Protocol]), Host: e.Host, Port: int(e.Port),
					Protocol: e.Protocol, ServerName: e.ServerName, PublicKey: e.RealityPublicKey.String, ShortID: e.RealityShortID.String,
					Flow: e.Flow, Obfs: e.ObfsPassword})
			}
			continue
		}
		endpoint, ok := strings.CutPrefix(node.Endpoint, "trojan://")
		if !ok {
			continue
		}
		host, p, err := net.SplitHostPort(endpoint)
		if err != nil || !validHost(host) {
			continue
		}
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			continue
		}
		result = append(result, server{Name: displayName(len(result)+1, node.Name, ""), Host: host, Port: int(port), Protocol: "trojan", ServerName: host})
	}
	return result
}

func validHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	if len(host) > 253 {
		return false
	}
	for _, part := range strings.Split(host, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		for _, r := range part {
			valid := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-'
			if !valid {
				return false
			}
		}
	}
	return true
}

// supported 过滤目标客户端能表达的代理项。Surge 的 VLESS、AnyTLS 与 Hysteria2 字段未经官方文档确认，只导出 Trojan。
func supported(list []server, format string) []server {
	if format != "surge" {
		return list
	}
	var out []server
	for _, n := range list {
		if n.Protocol == "trojan" {
			out = append(out, n)
		}
	}
	return out
}

func renderProfile(list []server, credential, format string) Profile {
	names := make([]string, 0, len(list))
	for _, n := range list {
		names = append(names, n.Name)
	}
	var buf strings.Builder
	switch format {
	case "links":
		lines := make([]string, 0, len(list))
		for _, n := range list {
			lines = append(lines, shareLink(n, credential))
		}
		body := base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))
		return Profile{"text/plain; charset=utf-8", "DTROS.txt", []byte(body)}
	case "surge":
		buf.WriteString("[General]\ndns-server = system\n\n[Proxy]\n")
		for _, n := range list {
			fmt.Fprintf(&buf, "%s = trojan, %s, %d, password=%s, sni=%s\n", n.Name, n.Host, n.Port, credential, n.ServerName)
		}
		fmt.Fprintf(&buf, "\n[Proxy Group]\nDTROS = select, %s\n\n[Rule]\nFINAL,DTROS\n", strings.Join(names, ", "))
		return Profile{"text/plain; charset=utf-8", "DTROS.conf", []byte(buf.String())}
	case "sing-box":
		type object = map[string]any
		out := []object{{"type": "selector", "tag": "DTROS", "outbounds": names}}
		for _, n := range list {
			out = append(out, singBoxOutbound(n, credential))
		}
		data, _ := json.Marshal(object{"inbounds": []object{{"type": "mixed", "listen": "127.0.0.1", "listen_port": 2080}}, "outbounds": out, "route": object{"final": "DTROS"}})
		return Profile{"application/json", "DTROS.json", data}
	default:
		buf.WriteString("mode: rule\nallow-lan: false\nproxies:\n")
		for _, n := range list {
			clashProxy(&buf, n, credential)
		}
		group, _ := json.Marshal(names)
		fmt.Fprintf(&buf, "proxy-groups:\n  - name: DTROS\n    type: select\n    proxies: %s\nrules:\n  - MATCH,DTROS\n", group)
		return Profile{"application/yaml", "DTROS.yaml", []byte(buf.String())}
	}
}

// singBoxOutbound 生成 sing-box 出站，按 server_name 正常校验证书。
func singBoxOutbound(n server, credential string) map[string]any {
	type object = map[string]any
	tlsConfig := object{"enabled": true, "server_name": n.ServerName}
	out := object{"type": n.Protocol, "tag": n.Name, "server": n.Host, "server_port": n.Port, "password": credential, "tls": tlsConfig}
	switch n.Protocol {
	case "vless_reality":
		delete(out, "password")
		out["type"], out["uuid"] = "vless", protocol.VLESSUUID(credential)
		if n.Flow != "" {
			out["flow"] = n.Flow
		}
		tlsConfig["utls"] = object{"enabled": true, "fingerprint": "chrome"}
		tlsConfig["reality"] = object{"enabled": true, "public_key": n.PublicKey, "short_id": n.ShortID}
	case "hysteria2":
		if n.Obfs != "" {
			out["obfs"] = object{"type": "salamander", "password": n.Obfs}
		}
	case "anytls":
		tlsConfig["utls"] = object{"enabled": true, "fingerprint": "chrome"}
	}
	return out
}

// clashProxy 生成 mihomo 代理项，不输出 skip-cert-verify。
func clashProxy(buf *strings.Builder, n server, credential string) {
	fmt.Fprintf(buf, "  - name: %q\n    server: %q\n    port: %d\n", n.Name, n.Host, n.Port)
	switch n.Protocol {
	case "vless_reality":
		fmt.Fprintf(buf, "    type: vless\n    uuid: %q\n    network: tcp\n    tls: true\n    udp: true\n    servername: %q\n    client-fingerprint: chrome\n", protocol.VLESSUUID(credential), n.ServerName)
		if n.Flow != "" {
			fmt.Fprintf(buf, "    flow: %s\n", n.Flow)
		}
		fmt.Fprintf(buf, "    reality-opts:\n      public-key: %q\n      short-id: %q\n", n.PublicKey, n.ShortID)
		return
	case "hysteria2":
		fmt.Fprintf(buf, "    type: hysteria2\n    password: %q\n    sni: %q\n    udp: true\n", credential, n.ServerName)
		if n.Obfs != "" {
			fmt.Fprintf(buf, "    obfs: salamander\n    obfs-password: %q\n", n.Obfs)
		}
	case "anytls":
		fmt.Fprintf(buf, "    type: anytls\n    password: %q\n    sni: %q\n    client-fingerprint: chrome\n    udp: true\n", credential, n.ServerName)
	default:
		fmt.Fprintf(buf, "    type: trojan\n    password: %q\n    sni: %q\n    udp: true\n", credential, n.ServerName)
	}
}

// component 按 encodeURIComponent 规则转义，用于用户信息与名称片段。
func component(v string) string {
	return strings.ReplaceAll(url.QueryEscape(v), "+", "%20")
}

// shareLink 生成通用分享链接。格式依据：VLESS 见 Xray-core 讨论 #716，Hysteria2 见官方 URI Scheme 文档，
// AnyTLS 见 anytls-go docs/uri_scheme.md，Trojan 见 trojan-go URL 草案。证书由公共 CA 签发，不输出 insecure 或指纹。
func shareLink(n server, credential string) string {
	q := url.Values{}
	var scheme, user string
	switch n.Protocol {
	case "vless_reality":
		scheme, user = "vless", protocol.VLESSUUID(credential)
		q.Set("encryption", "none")
		q.Set("security", "reality")
		q.Set("type", "tcp")
		q.Set("sni", n.ServerName)
		q.Set("fp", "chrome")
		q.Set("pbk", n.PublicKey)
		q.Set("sid", n.ShortID)
		if n.Flow != "" {
			q.Set("flow", n.Flow)
		}
	case "hysteria2":
		scheme, user = "hysteria2", credential
		q.Set("sni", n.ServerName)
		if n.Obfs != "" {
			q.Set("obfs", "salamander")
			q.Set("obfs-password", n.Obfs)
		}
	case "anytls":
		scheme, user = "anytls", credential
		q.Set("sni", n.ServerName)
	default:
		scheme, user = "trojan", credential
		q.Set("security", "tls")
		q.Set("type", "tcp")
		q.Set("sni", n.ServerName)
	}
	host := n.Host
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
		host = "[" + host + "]"
	}
	// Hysteria2 与 AnyTLS 文档使用 host:port/?query，VLESS 与 Trojan 惯例为 host:port?query。
	sep := "?"
	if scheme == "hysteria2" || scheme == "anytls" {
		sep = "/?"
	}
	return fmt.Sprintf("%s://%s@%s:%d%s%s#%s", scheme, component(user), host, n.Port, sep, q.Encode(), component(n.Name))
}
