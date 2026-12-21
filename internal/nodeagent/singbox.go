package nodeagent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"dtros.panel/backend/internal/nodes"
)

// sing-box 作为独立进程终结 VLESS+REALITY、Hysteria2 与 AnyTLS。节点进程生成其配置，
// 按 auth_user 把每个订阅路由到本地 SOCKS5 桥接，授权、路由策略、限速和计数仍由节点进程执行。

const (
	singBoxConfig = "sing-box.json"
	minReload     = 30 * time.Second
	// pruneInterval 内只有订阅移除时不重载 sing-box：桥接已立即拒绝被移除的订阅，重载只会中断其他用户的连接。
	pruneInterval  = time.Hour
	stopTimeout    = 5 * time.Second
	checkTimeout   = 30 * time.Second
	maxBackoff     = 30 * time.Second
	stableUptime   = time.Minute
	minMajor       = 1
	minMinor       = 12
	visionFlow     = "xtls-rprx-vision"
	inboundVLESS   = "vless-in"
	inboundHy2     = "hysteria2-in"
	inboundAnyTLS  = "anytls-in"
	outboundDeny   = "deny"
	outboundPrefix = "u-"
)

// Reality 是 VLESS+REALITY 入站的运营者配置。私钥为 X25519，base64url 无填充。
type Reality struct {
	Listen          string   `json:"listen"`
	Port            uint16   `json:"port"`
	ServerName      string   `json:"server_name"`
	HandshakeServer string   `json:"handshake_server"`
	HandshakePort   uint16   `json:"handshake_port"`
	PrivateKey      string   `json:"private_key"`
	ShortIDs        []string `json:"short_ids"`
	Flow            string   `json:"flow"`
}

// Hysteria2 是 Hysteria2 入站配置。证书缺省时使用节点 TLS 证书。
type Hysteria2 struct {
	Listen       string `json:"listen"`
	Port         uint16 `json:"port"`
	Certificate  string `json:"certificate"`
	Key          string `json:"key"`
	UpMbps       int    `json:"up_mbps"`
	DownMbps     int    `json:"down_mbps"`
	ObfsPassword string `json:"obfs_password"`
}

// AnyTLS 是 AnyTLS 入站配置。证书缺省时使用节点 TLS 证书。
type AnyTLS struct {
	Listen        string   `json:"listen"`
	Port          uint16   `json:"port"`
	Certificate   string   `json:"certificate"`
	Key           string   `json:"key"`
	PaddingScheme []string `json:"padding_scheme"`
}

// Protocols 是节点本地协议文件，含 REALITY 私钥，权限应为 0600。
type Protocols struct {
	VLESS     *Reality   `json:"vless_reality"`
	Hysteria2 *Hysteria2 `json:"hysteria2"`
	AnyTLS    *AnyTLS    `json:"anytls"`
}

var (
	hostname = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	shortID  = regexp.MustCompile(`^([0-9a-f]{2}){0,8}$`)
)

func listenAddr(v string) (string, bool) {
	if v == "" {
		return "::", true
	}
	ip, err := netip.ParseAddr(v)
	if err != nil {
		return "", false
	}
	return ip.String(), true
}

// LoadProtocols 读取并校验协议文件，缺省证书路径取节点 TLS 证书。
func LoadProtocols(path, certificate, key string) (Protocols, error) {
	var p Protocols
	raw, err := os.ReadFile(path)
	if err != nil {
		return p, errors.New("cannot read protocols file")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil {
		return p, errors.New("invalid protocols file")
	}
	if p.VLESS == nil && p.Hysteria2 == nil && p.AnyTLS == nil {
		return p, errors.New("protocols file enables no protocol")
	}
	tcp := map[uint16]bool{}
	if v := p.VLESS; v != nil {
		var ok bool
		if v.Listen, ok = listenAddr(v.Listen); !ok || v.Port == 0 {
			return p, errors.New("invalid vless_reality listen address or port")
		}
		tcp[v.Port] = true
		if v.HandshakePort == 0 {
			v.HandshakePort = 443
		}
		if v.Flow == "" {
			v.Flow = visionFlow
		}
		k, err := base64.RawURLEncoding.Strict().DecodeString(v.PrivateKey)
		if err != nil || len(k) != 32 || !hostname.MatchString(v.ServerName) || (!hostname.MatchString(v.HandshakeServer) && !validIP(v.HandshakeServer)) ||
			len(v.ShortIDs) == 0 || len(v.ShortIDs) > 16 || (v.Flow != visionFlow && v.Flow != "none") {
			return p, errors.New("invalid vless_reality settings")
		}
		if v.Flow == "none" {
			v.Flow = ""
		}
		for _, id := range v.ShortIDs {
			if !shortID.MatchString(id) {
				return p, errors.New("invalid vless_reality short id")
			}
		}
	}
	if h := p.Hysteria2; h != nil {
		var ok bool
		if h.Listen, ok = listenAddr(h.Listen); !ok || h.Port == 0 || h.UpMbps < 0 || h.DownMbps < 0 {
			return p, errors.New("invalid hysteria2 settings")
		}
		h.Certificate, h.Key = orDefault(h.Certificate, certificate), orDefault(h.Key, key)
	}
	if t := p.AnyTLS; t != nil {
		var ok bool
		if t.Listen, ok = listenAddr(t.Listen); !ok || t.Port == 0 || tcp[t.Port] {
			return p, errors.New("invalid anytls listen address or port")
		}
		t.Certificate, t.Key = orDefault(t.Certificate, certificate), orDefault(t.Key, key)
	}
	return p, nil
}

func validIP(v string) bool {
	_, err := netip.ParseAddr(v)
	return err == nil
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

type member struct{ id, credential string }

type object = map[string]any

func tlsFile(cert, key string) object {
	return object{"enabled": true, "certificate_path": cert, "key_path": key}
}

// render 生成确定性的 sing-box 配置。未匹配任何订阅的连接一律拒绝，UDP 转发尚未支持也一律拒绝。
func render(p Protocols, members []member, bridgePort int, password func(string) string, clash *clashAPI) ([]byte, error) {
	var inbounds []object
	var tags []any
	users := func(build func(member) object) []object {
		out := make([]object, 0, len(members))
		for _, m := range members {
			out = append(out, build(m))
		}
		return out
	}
	if v := p.VLESS; v != nil {
		ids := make([]any, len(v.ShortIDs))
		for i, s := range v.ShortIDs {
			ids[i] = s
		}
		inbounds = append(inbounds, object{
			"type": "vless", "tag": inboundVLESS, "listen": v.Listen, "listen_port": v.Port,
			"users": users(func(m member) object {
				u := object{"name": m.id, "uuid": nodes.VLESSUUID(m.credential)}
				if v.Flow != "" {
					u["flow"] = v.Flow
				}
				return u
			}),
			"tls": object{"enabled": true, "server_name": v.ServerName, "reality": object{
				"enabled": true, "handshake": object{"server": v.HandshakeServer, "server_port": v.HandshakePort},
				"private_key": v.PrivateKey, "short_id": ids,
			}},
		})
		tags = append(tags, inboundVLESS)
	}
	if h := p.Hysteria2; h != nil {
		in := object{
			"type": "hysteria2", "tag": inboundHy2, "listen": h.Listen, "listen_port": h.Port,
			"users": users(func(m member) object { return object{"name": m.id, "password": m.credential} }),
			"tls":   tlsFile(h.Certificate, h.Key),
		}
		if h.UpMbps > 0 {
			in["up_mbps"] = h.UpMbps
		}
		if h.DownMbps > 0 {
			in["down_mbps"] = h.DownMbps
		}
		if h.ObfsPassword != "" {
			in["obfs"] = object{"type": "salamander", "password": h.ObfsPassword}
		}
		inbounds = append(inbounds, in)
		tags = append(tags, inboundHy2)
	}
	if t := p.AnyTLS; t != nil {
		in := object{
			"type": "anytls", "tag": inboundAnyTLS, "listen": t.Listen, "listen_port": t.Port,
			"users": users(func(m member) object { return object{"name": m.id, "password": m.credential} }),
			"tls":   tlsFile(t.Certificate, t.Key),
		}
		if len(t.PaddingScheme) > 0 {
			in["padding_scheme"] = t.PaddingScheme
		}
		inbounds = append(inbounds, in)
		tags = append(tags, inboundAnyTLS)
	}
	// 第一个出站为缺省出站，指向桥接但凭证无效，任何漏网连接都会被桥接拒绝而不会记到某个订阅。
	outbounds := []object{{"type": "socks", "tag": outboundDeny, "server": "127.0.0.1", "server_port": bridgePort, "version": "5", "username": "deny", "password": "deny"}}
	rules := []object{}
	for _, m := range members {
		tag := outboundPrefix + m.id
		outbounds = append(outbounds, object{"type": "socks", "tag": tag, "server": "127.0.0.1", "server_port": bridgePort, "version": "5", "username": m.id, "password": password(m.id)})
		rules = append(rules, object{"auth_user": []any{m.id}, "action": "route", "outbound": tag})
	}
	rules = append(rules, object{"inbound": tags, "action": "reject"})
	cfg := object{
		"log":       object{"disabled": true},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route":     object{"rules": rules, "final": outboundDeny},
	}
	if clash != nil {
		// 仅供本机设备限额读取连接表，回环监听且带随机密钥。
		cfg["experimental"] = object{"clash_api": object{"external_controller": clash.addr, "secret": clash.secret}}
	}
	return json.MarshalIndent(cfg, "", "  ")
}

// singBox 监管 sing-box 进程：首次快照就绪后启动，成员变化时校验新配置再以 SIGHUP 重载，异常退出后退避重启。
type singBox struct {
	bin, dir    string
	protocols   Protocols
	bridgePort  int
	password    func(string) string
	placeholder member
	minReload   time.Duration
	clash       *clashAPI

	mu      sync.Mutex
	members []member
	ready   bool
	// force 要求即使配置未变也重载一次，用于证书续期后让 sing-box 重新读取证书文件。
	force  bool
	notify chan struct{}
}

// singBoxVersion 读取 sing-box version 输出并要求不低于 1.12（AnyTLS 入站所需）。
func singBoxVersion(ctx context.Context, bin string) (string, error) {
	if !filepath.IsAbs(bin) {
		return "", errors.New("sing-box path must be absolute")
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version").Output()
	if err != nil {
		return "", errors.New("cannot run sing-box version")
	}
	first, _, _ := strings.Cut(string(out), "\n")
	version, ok := strings.CutPrefix(strings.TrimSpace(first), "sing-box version ")
	parts := strings.SplitN(version, ".", 3)
	if !ok || len(parts) < 2 {
		return "", errors.New("unrecognized sing-box version")
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || major < minMajor || (major == minMajor && minor < minMinor) {
		return "", fmt.Errorf("sing-box %s is older than %d.%d", version, minMajor, minMinor)
	}
	return version, nil
}

// removalsOnly 判断 next 相对 applied 只有移除（凭证变化视为新增）。
func removalsOnly(next, applied []member, placeholder member) bool {
	if len(applied) == 0 {
		return false
	}
	if len(next) == 1 && next[0] == placeholder {
		return true
	}
	have := make(map[member]bool, len(applied))
	for _, m := range applied {
		have[m] = true
	}
	for _, m := range next {
		if !have[m] {
			return false
		}
	}
	return true
}

// update 提交最新成员列表。重复提交只保留最后一份。
func (b *singBox) update(members []member) {
	sorted := slices.Clone(members)
	slices.SortFunc(sorted, func(x, y member) int { return strings.Compare(x.id, y.id) })
	b.mu.Lock()
	b.members, b.ready = sorted, true
	b.mu.Unlock()
	select {
	case b.notify <- struct{}{}:
	default:
	}
}

// reloadCertificates 在证书文件更新后请求 sing-box 重载，仍受最小重载间隔约束。
func (b *singBox) reloadCertificates() {
	b.mu.Lock()
	b.force = true
	b.mu.Unlock()
	select {
	case b.notify <- struct{}{}:
	default:
	}
}

func (b *singBox) forced() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.force
}

func (b *singBox) current() ([]member, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.members) == 0 && b.ready {
		// sing-box 入站要求至少一个用户，空列表时放入不对外发放的占位用户，其连接被兜底规则拒绝。
		return []member{b.placeholder}, true
	}
	return b.members, b.ready
}

func (b *singBox) write(raw []byte) (string, error) {
	path := filepath.Join(b.dir, singBoxConfig)
	tmp, err := os.CreateTemp(b.dir, singBoxConfig+".*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err = tmp.Write(raw); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return path, os.Rename(tmp.Name(), path)
}

// check 用 sing-box check 校验候选配置，失败时不覆盖正在使用的配置。
func (b *singBox) check(ctx context.Context, raw []byte) error {
	tmp, err := os.CreateTemp(b.dir, "candidate-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err = tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	// 输出可能包含配置片段，不写入日志。
	if exec.CommandContext(ctx, b.bin, "check", "-c", tmp.Name()).Run() != nil {
		return errors.New("sing-box rejected generated config")
	}
	return nil
}

func stopProcess(cmd *exec.Cmd, exited <-chan struct{}) {
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-exited:
	case <-time.After(stopTimeout):
		_ = cmd.Process.Kill()
		<-exited
	}
}

func (b *singBox) run(ctx context.Context) {
	var (
		cmd        *exec.Cmd
		exited     chan struct{}
		applied    []byte
		members0   []member // 已应用的成员
		lastApply  time.Time
		startedAt  time.Time
		backoff    = time.Second
		retry      *time.Timer
		retryC     <-chan time.Time
		scheduleIn = func(d time.Duration) {
			if retry != nil {
				retry.Stop()
			}
			retry = time.NewTimer(d)
			retryC = retry.C
		}
	)
	defer func() {
		if retry != nil {
			retry.Stop()
		}
		if cmd != nil {
			stopProcess(cmd, exited)
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.notify:
		case <-retryC:
			retryC = nil
		case <-exited:
			cmd, exited, applied, members0 = nil, nil, nil, nil
			if time.Since(startedAt) > stableUptime {
				backoff = time.Second
			}
			slog.Warn("sing-box 已退出，稍后重启", "after", backoff)
			scheduleIn(backoff)
			backoff = min(backoff*2, maxBackoff)
			continue
		}
		members, ready := b.current()
		if !ready {
			continue
		}
		raw, err := render(b.protocols, members, b.bridgePort, b.password, b.clash)
		if err != nil {
			slog.Error("无法生成 sing-box 配置")
			continue
		}
		force := b.forced()
		if cmd != nil && bytes.Equal(raw, applied) && !force {
			continue
		}
		if cmd != nil && !force && removalsOnly(members, members0, b.placeholder) {
			if wait := pruneInterval - time.Since(lastApply); wait > 0 {
				scheduleIn(wait)
				continue
			}
		}
		// 重载会中断 sing-box 现有连接，限制频率。已撤销的订阅在重载前已由桥接拒绝。
		if wait := b.minReload - time.Since(lastApply); cmd != nil && wait > 0 {
			scheduleIn(wait)
			continue
		}
		if err = b.check(ctx, raw); err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("sing-box 配置校验失败，保留现有配置", "error", err)
			scheduleIn(maxBackoff)
			continue
		}
		path, err := b.write(raw)
		if err != nil {
			slog.Error("无法写入 sing-box 配置", "error", err)
			scheduleIn(maxBackoff)
			continue
		}
		lastApply, applied, members0 = time.Now(), raw, members
		b.mu.Lock()
		b.force = false
		b.mu.Unlock()
		if cmd != nil {
			if err = cmd.Process.Signal(syscall.SIGHUP); err != nil {
				slog.Warn("sing-box 重载信号失败")
			}
			continue
		}
		next := exec.Command(b.bin, "run", "-c", path)
		next.Dir = b.dir
		if err = next.Start(); err != nil {
			slog.Error("无法启动 sing-box", "error", err)
			applied = nil
			scheduleIn(backoff)
			backoff = min(backoff*2, maxBackoff)
			continue
		}
		cmd, startedAt = next, time.Now()
		exited = make(chan struct{})
		go func(c *exec.Cmd, done chan<- struct{}) {
			_ = c.Wait()
			close(done)
		}(cmd, exited)
		slog.Info("sing-box 已启动", "members", len(members))
	}
}
