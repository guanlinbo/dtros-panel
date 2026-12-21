// Package dbtls 为 Compose 内的 PostgreSQL 签发私有 CA 与服务端证书（决策 0018）。
// 只用标准库；可重复执行，只在缺失、不匹配或临近到期时重签。
package dbtls

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	caLifetime     = 10 * 365 * 24 * time.Hour
	serverLifetime = 397 * 24 * time.Hour
	// renewBefore 内到期的证书在下次运行时重签。
	renewBefore = 30 * 24 * time.Hour
)

// Options 描述三个目录：CADir 存 CA 私钥（只给签发进程），ServerDir 存服务端私钥与证书（只给数据库），
// TrustDir 存 CA 证书（给全部客户端）。UID、GID 为服务端文件属主，小于 0 时不修改。
type Options struct {
	CADir     string
	ServerDir string
	TrustDir  string
	Hosts     []string
	UID, GID  int
	Rotate    bool
	Now       func() time.Time
}

// Result 只含可公开的信息：是否新签、指纹与到期时间。
type Result struct {
	CAIssued, ServerIssued bool
	CAFingerprint          string
	ServerFingerprint      string
	ServerExpires          time.Time
}

func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// Ensure 保证 CA、信任文件与服务端证书齐备且有效。
func Ensure(o Options) (Result, error) {
	var r Result
	if len(o.Hosts) == 0 || o.CADir == "" || o.ServerDir == "" || o.TrustDir == "" {
		return r, errors.New("dbtls: directories and at least one host required")
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	ca, key, err := loadCA(o.CADir, now())
	if err != nil {
		if ca, key, err = newCA(o.CADir, now()); err != nil {
			return r, err
		}
		r.CAIssued = true
	}
	r.CAFingerprint = Fingerprint(ca.Raw)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw})
	trust := filepath.Join(o.TrustDir, "ca.crt")
	if old, err := os.ReadFile(trust); err != nil || !bytes.Equal(old, caPEM) {
		if err = writeFile(trust, caPEM, 0o644, -1, -1); err != nil {
			return r, err
		}
	}
	cert, valid := currentServer(o, ca, now())
	if !valid || o.Rotate || r.CAIssued {
		if cert, err = newServer(o, ca, key, now()); err != nil {
			return r, err
		}
		r.ServerIssued = true
	}
	r.ServerFingerprint = Fingerprint(cert.Raw)
	r.ServerExpires = cert.NotAfter
	return r, nil
}

func readCert(path string) (*x509.Certificate, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("dbtls: not a PEM certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

func loadCA(dir string, now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	cert, err := readCert(filepath.Join(dir, "ca.crt"))
	if err != nil {
		return nil, nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ca.key"))
	if err != nil {
		return nil, nil, err
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, nil, errors.New("dbtls: not a PEM private key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || !key.PublicKey.Equal(cert.PublicKey) || !cert.IsCA || now.Add(renewBefore).After(cert.NotAfter) {
		return nil, nil, errors.New("dbtls: CA unusable")
	}
	return cert, key, nil
}

// currentServer 检查已有服务端证书：由当前 CA 签发、主机名一致、未临近到期，且私钥文件存在。
// 签发进程不读取服务端私钥（属主是数据库用户），只确认文件存在。
func currentServer(o Options, ca *x509.Certificate, now time.Time) (*x509.Certificate, bool) {
	cert, err := readCert(filepath.Join(o.ServerDir, "server.crt"))
	if err != nil {
		return nil, false
	}
	if _, err = os.Stat(filepath.Join(o.ServerDir, "server.key")); err != nil {
		return nil, false
	}
	if cert.CheckSignatureFrom(ca) != nil || now.Add(renewBefore).After(cert.NotAfter) {
		return nil, false
	}
	dns, ips := split(o.Hosts)
	have := make([]string, 0, len(cert.IPAddresses))
	for _, ip := range cert.IPAddresses {
		have = append(have, ip.String())
	}
	want := make([]string, 0, len(ips))
	for _, ip := range ips {
		want = append(want, ip.String())
	}
	slices.Sort(have)
	slices.Sort(want)
	sortedDNS := slices.Sorted(slices.Values(cert.DNSNames))
	return cert, slices.Equal(sortedDNS, slices.Sorted(slices.Values(dns))) && slices.Equal(have, want)
}

func split(hosts []string) ([]string, []net.IP) {
	var dns []string
	var ips []net.IP
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			ips = append(ips, ip)
		} else if !slices.Contains(dns, h) {
			dns = append(dns, h)
		}
	}
	return dns, ips
}

func serial() (*big.Int, error) {
	return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
}

func newCA(dir string, now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	sn, err := serial()
	if err != nil {
		return nil, nil, err
	}
	tpl := &x509.Certificate{
		SerialNumber:          sn,
		Subject:               pkix.Name{CommonName: "DTROS database CA"},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(caLifetime),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	if err = writeFile(filepath.Join(dir, "ca.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), 0o600, -1, -1); err != nil {
		return nil, nil, err
	}
	if err = writeFile(filepath.Join(dir, "ca.crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644, -1, -1); err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func newServer(o Options, ca *x509.Certificate, caKey *ecdsa.PrivateKey, now time.Time) (*x509.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	sn, err := serial()
	if err != nil {
		return nil, err
	}
	dns, ips := split(o.Hosts)
	tpl := &x509.Certificate{
		SerialNumber: sn,
		Subject:      pkix.Name{CommonName: o.Hosts[0]},
		NotBefore:    now.Add(-5 * time.Minute),
		NotAfter:     now.Add(serverLifetime),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dns,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	// 先换私钥再换证书；两次 rename 之间崩溃时证书仍不匹配，下次以 -rotate 重签。
	if err = writeFile(filepath.Join(o.ServerDir, "server.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), 0o600, o.UID, o.GID); err != nil {
		return nil, err
	}
	if err = writeFile(filepath.Join(o.ServerDir, "server.crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644, o.UID, o.GID); err != nil {
		return nil, err
	}
	return x509.ParseCertificate(der)
}

// writeFile 在同目录写临时文件，设置权限与属主后 rename，读者不会看到半个文件。
func writeFile(path string, data []byte, mode os.FileMode, uid, gid int) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	if err == nil && uid >= 0 {
		err = f.Chown(uid, gid)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("dbtls: write %s: %w", filepath.Base(path), err)
	}
	return os.Rename(tmp, path)
}
