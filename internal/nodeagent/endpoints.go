package nodeagent

import (
	"context"
	"crypto/ecdh"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strconv"

	"dtros.panel/backend/internal/nodes"
)

// serverName 读取证书链并按公共根证书校验，返回客户端 SNI。禁止自签名证书：无法按域名通过校验时拒绝启动。
// roots 为空时使用系统根证书，测试可注入自有根证书。
func serverName(certFile, keyFile, host string, roots *x509.CertPool) (string, error) {
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil || len(pair.Certificate) == 0 {
		return "", errors.New("cannot load certificate")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return "", errors.New("cannot parse certificate")
	}
	name := host
	if name == "" || leaf.VerifyHostname(name) != nil {
		if len(leaf.DNSNames) == 0 {
			return "", errors.New("certificate has no DNS name")
		}
		name = leaf.DNSNames[0]
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return "", errors.New("certificate must be issued for a domain name")
	}
	intermediates := x509.NewCertPool()
	for _, raw := range pair.Certificate[1:] {
		if c, err := x509.ParseCertificate(raw); err == nil {
			intermediates.AddCert(c)
		}
	}
	if _, err = leaf.Verify(x509.VerifyOptions{DNSName: name, Intermediates: intermediates, Roots: roots}); err != nil {
		return "", errors.New("certificate is not trusted for " + name + ": self-signed certificates are not allowed")
	}
	return name, nil
}

// realityPublicKey 由 X25519 私钥推导客户端使用的公钥。
func realityPublicKey(private string) (string, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(private)
	if err != nil {
		return "", err
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), nil
}

func listenPort(addr string) (int32, error) {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(p, 10, 16)
	if err != nil || n == 0 {
		return 0, errors.New("invalid listen port")
	}
	return int32(n), nil
}

// buildEndpoints 汇总本节点对外端点。host 为运营者声明的客户端地址，为空时由面板取来源地址。
func buildEndpoints(c Config, p *Protocols, roots *x509.CertPool) (nodes.EndpointReport, error) {
	report := nodes.EndpointReport{Host: c.Host, Endpoints: []nodes.Endpoint{}}
	tlsEndpoint := func(protocol string, port uint16, certFile, keyFile string) error {
		name, err := serverName(certFile, keyFile, c.Host, roots)
		if err != nil {
			return err
		}
		report.Endpoints = append(report.Endpoints, nodes.Endpoint{Protocol: protocol, Port: int32(port), ServerName: name})
		return nil
	}
	if p != nil && p.VLESS != nil {
		public, err := realityPublicKey(p.VLESS.PrivateKey)
		if err != nil {
			return report, errors.New("invalid REALITY private key")
		}
		report.Endpoints = append(report.Endpoints, nodes.Endpoint{Protocol: "vless_reality", Port: int32(p.VLESS.Port),
			ServerName: p.VLESS.ServerName, RealityPublicKey: public, RealityShortID: p.VLESS.ShortIDs[0], Flow: p.VLESS.Flow})
	}
	if p != nil && p.Hysteria2 != nil {
		if err := tlsEndpoint("hysteria2", p.Hysteria2.Port, p.Hysteria2.Certificate, p.Hysteria2.Key); err != nil {
			return report, err
		}
		report.Endpoints[len(report.Endpoints)-1].ObfsPassword = p.Hysteria2.ObfsPassword
	}
	if p != nil && p.AnyTLS != nil {
		if err := tlsEndpoint("anytls", p.AnyTLS.Port, p.AnyTLS.Certificate, p.AnyTLS.Key); err != nil {
			return report, err
		}
	}
	if c.Listen != "" {
		port, err := listenPort(c.Listen)
		if err != nil {
			return report, err
		}
		if err = tlsEndpoint("trojan", uint16(port), c.Certificate, c.PrivateKey); err != nil {
			return report, err
		}
	}
	if c.Host != "" {
		if ip, err := netip.ParseAddr(c.Host); err == nil && !nodes.PublicAddr(ip) {
			return report, errors.New("DTROS_NODE_HOST must be a public address or DNS name")
		}
	}
	return report, nil
}

// reportEndpoints 在端点变化或尚未被面板接受时上报。
func (a *agent) reportEndpoints(ctx context.Context) {
	if a.endpoints == nil {
		return
	}
	raw, err := json.Marshal(a.endpoints)
	if err != nil {
		return
	}
	sum := sha256.Sum256(raw)
	if a.endpointsSent == sum {
		return
	}
	if err = a.call(ctx, "endpoints", a.endpoints, nil); err != nil {
		slog.Warn("协议端点上报失败，下次同步重试", "error", err)
		return
	}
	a.endpointsSent = sum
	slog.Info("协议端点已上报", "count", len(a.endpoints.Endpoints))
}
