package subscription

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/platform/keys"
)

// 导入地址只能用于指定设备的配置拉取，原始密钥不进入地址或存储。
const importPurpose = "subscription-import/v1"

type ImportLink struct {
	Token     string `json:"token"`
	Available int    `json:"available"`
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
	sealed, err := s.imports.Seal(importPurpose, append(source.Digest, id.Bytes[:]...))
	if err != nil {
		return ImportLink{}, err
	}
	return ImportLink{base64.RawURLEncoding.EncodeToString(sealed), len(compatible(list))}, nil
}

func (s *Service) Profile(ctx context.Context, token, format string) (Profile, error) {
	if s.imports == nil || s.credential == nil {
		return Profile{}, auth.Unavailable
	}
	if format != "clash" && format != "sing-box" && format != "surge" {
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
	return renderProfile(compatible(feed.Nodes), feed.Credential, format), nil
}

type server struct {
	Name, Host string
	Port       int
}

// 只接收明确的 Trojan TLS 地址。禁止把端点中的用户名、路径或控制字符拼入配置。
func compatible(nodes []db.VisibleNodesRow) []server {
	var result []server
	for _, node := range nodes {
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
		name := fmt.Sprintf("%02d %s", len(result)+1, strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r >= '一' && r <= '鿿' {
				return r
			}
			return ' '
		}, node.Name))
		result = append(result, server{strings.TrimSpace(name), host, int(port)})
	}
	return result
}

func validHost(host string) bool {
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

func renderProfile(list []server, credential, format string) Profile {
	names := make([]string, 0, len(list))
	for _, n := range list {
		names = append(names, n.Name)
	}
	var buf strings.Builder
	switch format {
	case "surge":
		buf.WriteString("[General]\ndns-server = system\n\n[Proxy]\n")
		for _, n := range list {
			fmt.Fprintf(&buf, "%s = trojan, %s, %d, password=%s, sni=%s\n", n.Name, n.Host, n.Port, credential, n.Host)
		}
		fmt.Fprintf(&buf, "\n[Proxy Group]\nDTROS = select, %s\n\n[Rule]\nFINAL,DTROS\n", strings.Join(names, ", "))
		return Profile{"text/plain; charset=utf-8", "DTROS.conf", []byte(buf.String())}
	case "sing-box":
		type object = map[string]any
		out := []object{{"type": "selector", "tag": "DTROS", "outbounds": names}}
		for _, n := range list {
			out = append(out, object{"type": "trojan", "tag": n.Name, "server": n.Host, "server_port": n.Port, "password": credential, "tls": object{"enabled": true, "server_name": n.Host}})
		}
		data, _ := json.Marshal(object{"inbounds": []object{{"type": "mixed", "listen": "127.0.0.1", "listen_port": 2080}}, "outbounds": out, "route": object{"final": "DTROS"}})
		return Profile{"application/json", "DTROS.json", data}
	default:
		buf.WriteString("mode: rule\nallow-lan: false\nproxies:\n")
		for _, n := range list {
			fmt.Fprintf(&buf, "  - name: %q\n    type: trojan\n    server: %q\n    port: %d\n    password: %q\n    sni: %q\n", n.Name, n.Host, n.Port, credential, n.Host)
		}
		group, _ := json.Marshal(names)
		fmt.Fprintf(&buf, "proxy-groups:\n  - name: DTROS\n    type: select\n    proxies: %s\nrules:\n  - MATCH,DTROS\n", group)
		return Profile{"application/yaml", "DTROS.yaml", []byte(buf.String())}
	}
}
