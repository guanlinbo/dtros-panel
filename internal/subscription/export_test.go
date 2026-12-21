package subscription

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/protocol"
)

func TestShareLinks(t *testing.T) {
	node := ID{Bytes: [16]byte{1}, Valid: true}
	nodes := []db.VisibleNodesRow{{ID: node, Name: "香港 HK"}}
	key := strings.Repeat("A", 43)
	endpoints := []db.VisibleEndpointsRow{
		{NodeID: node, Protocol: "vless_reality", Host: "hk.example.com", Port: 443, ServerName: "hk.example.com",
			RealityPublicKey: pgtype.Text{String: key, Valid: true}, RealityShortID: pgtype.Text{String: "0123abcd", Valid: true}, Flow: "xtls-rprx-vision"},
		{NodeID: node, Protocol: "hysteria2", Host: "2001:db8::1", Port: 443, ServerName: "hk.example.com", ObfsPassword: "o_1"},
		{NodeID: node, Protocol: "anytls", Host: "hk.example.com", Port: 9443, ServerName: "hk.example.com"},
		{NodeID: node, Protocol: "trojan", Host: "hk.example.com", Port: 8443, ServerName: "hk.example.com"},
	}
	credential := "p@ss/w+rd"
	profile, ok := Export(nodes, endpoints, credential, "links")
	if !ok {
		t.Fatal("no links")
	}
	raw, err := base64.StdEncoding.DecodeString(string(profile.Body))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines %q", lines)
	}
	want := []struct {
		scheme, user, host, port string
		query                    map[string]string
	}{
		{"vless", protocol.VLESSUUID(credential), "hk.example.com", "443", map[string]string{"encryption": "none", "security": "reality", "type": "tcp",
			"sni": "hk.example.com", "fp": "chrome", "pbk": key, "sid": "0123abcd", "flow": "xtls-rprx-vision"}},
		{"hysteria2", credential, "2001:db8::1", "443", map[string]string{"sni": "hk.example.com", "obfs": "salamander", "obfs-password": "o_1"}},
		{"anytls", credential, "hk.example.com", "9443", map[string]string{"sni": "hk.example.com"}},
		{"trojan", credential, "hk.example.com", "8443", map[string]string{"security": "tls", "type": "tcp", "sni": "hk.example.com"}},
	}
	for i, line := range lines {
		u, err := url.Parse(line)
		if err != nil {
			t.Fatal(err)
		}
		w := want[i]
		if u.Scheme != w.scheme || u.User.Username() != w.user || u.Hostname() != w.host || u.Port() != w.port || !strings.HasPrefix(u.Fragment, fmt.Sprintf("%02d 香港 HK ", i+1)) {
			t.Errorf("link %d = %s", i, line)
		}
		q := u.Query()
		if len(q) != len(w.query) {
			t.Errorf("link %d query %v", i, q)
		}
		for k, v := range w.query {
			if q.Get(k) != v {
				t.Errorf("link %d %s = %q want %q", i, k, q.Get(k), v)
			}
		}
		if strings.Contains(line, "insecure") || strings.Contains(line, "pinSHA256") || strings.Contains(line, "allowInsecure") {
			t.Errorf("link %d skips verification: %s", i, line)
		}
	}
}
