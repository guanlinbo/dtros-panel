package nodeagent

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

const (
	handshakeTimeout = 10 * time.Second
	dialTimeout      = 10 * time.Second
	idleTimeout      = 5 * time.Minute
	maxDomain        = 253
)

// stream 记录一条已授权连接，快照切换时据此复核并按需断开。
type stream struct {
	cancel  context.CancelFunc
	key     [28]byte
	user    grant
	host    string
	ip      netip.Addr
	country string
	// client 为客户端来源地址，仅 Trojan 直连可得，用于设备限额。
	client netip.Addr
	// udp 表示 UDP 关联：没有单一目标，策略在每个数据报上检查，登记与撤销时跳过目标策略。
	udp bool
}

// request 是协议无关的出站请求。key 为 SHA224(凭证)，Trojan 直接携带，其余协议由本地桥接按订阅查得。
type request struct {
	key  [28]byte
	host string
	addr netip.Addr
	port uint16
	// client 为客户端来源地址，经 sing-box 桥接时为空。
	client netip.Addr
	// udp 表示 Trojan UDP ASSOCIATE 请求。
	udp bool
}

var (
	errHandshake = errors.New("invalid proxy request")
	// errPortZero 表示地址完整但端口为 0，UDP ASSOCIATE 的客户端提示允许如此。
	errPortZero = errors.New("zero port")
)

func crlf(r io.Reader) error {
	var b [2]byte
	if _, err := io.ReadFull(r, b[:]); err != nil || b != [2]byte{'\r', '\n'} {
		return errHandshake
	}
	return nil
}

// readAddress 读取 Trojan 与 SOCKS5 共用的 ATYP DST.ADDR DST.PORT 编码。
func readAddress(r io.Reader, atyp byte, out *request) error {
	switch atyp {
	case 1:
		var ip [4]byte
		if _, err := io.ReadFull(r, ip[:]); err != nil {
			return errHandshake
		}
		out.addr = netip.AddrFrom4(ip)
	case 4:
		var ip [16]byte
		if _, err := io.ReadFull(r, ip[:]); err != nil {
			return errHandshake
		}
		out.addr = netip.AddrFrom16(ip).Unmap()
	case 3:
		var n [1]byte
		if _, err := io.ReadFull(r, n[:]); err != nil || n[0] == 0 || int(n[0]) > maxDomain {
			return errHandshake
		}
		name := make([]byte, n[0])
		if _, err := io.ReadFull(r, name); err != nil {
			return errHandshake
		}
		out.host = string(name)
		// 以域名形式提交的 IP 字面量按 IP 处理，避免绕过域名规则判定。
		if ip, err := netip.ParseAddr(out.host); err == nil {
			out.host, out.addr = "", ip.Unmap()
		}
	default:
		return errHandshake
	}
	var port [2]byte
	if _, err := io.ReadFull(r, port[:]); err != nil {
		return errHandshake
	}
	out.port = binary.BigEndian.Uint16(port[:])
	if out.port == 0 {
		return errPortZero
	}
	return nil
}

// readRequest 解析 Trojan 请求头：hex(SHA224(password)) CRLF CMD ATYP DST.ADDR DST.PORT CRLF。CMD 1 为 CONNECT，3 为 UDP ASSOCIATE。
func readRequest(r io.Reader) (request, error) {
	var out request
	var hexKey [56]byte
	if _, err := io.ReadFull(r, hexKey[:]); err != nil {
		return out, errHandshake
	}
	if n, err := hex.Decode(out.key[:], hexKey[:]); err != nil || n != len(out.key) {
		return out, errHandshake
	}
	if crlf(r) != nil {
		return out, errHandshake
	}
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil || (head[0] != 1 && head[0] != 3) {
		return out, errHandshake
	}
	out.udp = head[0] == 3
	// UDP ASSOCIATE 的地址只是占位，端口可为 0。
	if err := readAddress(r, head[1], &out); (err != nil && (!out.udp || !errors.Is(err, errPortZero))) || crlf(r) != nil {
		return out, errHandshake
	}
	return out, nil
}

var reserved = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("64:ff9b::/96"),
}

// public 只允许全局单播公网地址，拒绝回环、私有、链路本地、组播、共享地址和文档地址。
func public(ip netip.Addr) bool {
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range reserved {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// authorize 在锁内查找授权并选出第一个通过策略的已解析地址。
func (a *agent) authorize(req request, candidates []netip.Addr) (grant, netip.Addr, string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if a.live == nil || !now.Before(a.live.until) {
		return grant{}, netip.Addr{}, "", false
	}
	g, ok := a.live.users[req.key]
	if !ok || (!g.expires.IsZero() && !now.Before(g.expires)) {
		return grant{}, netip.Addr{}, "", false
	}
	for _, ip := range candidates {
		cc := a.geo.lookup(ip)
		if a.permit(ip) && a.live.allows(g, req.host, ip, cc) {
			return g, ip, cc, true
		}
	}
	return grant{}, netip.Addr{}, "", false
}

func (a *agent) known(key [28]byte) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.live == nil {
		return false
	}
	_, ok := a.live.users[key]
	return ok
}

// session 是已通过授权并已拨通的出站连接。
type session struct {
	ctx    context.Context
	cancel context.CancelFunc
	remote net.Conn
	stream *stream
	meter  *meter
}

func (s *session) close(a *agent) {
	s.cancel()
	_ = s.remote.Close()
	a.unregister(s.stream)
}

// open 解析目标、按策略选址、只拨已检查的具体地址并登记连接。
func (a *agent) open(parent context.Context, req request) (*session, bool) {
	if !a.cfg.Ports[req.port] || !a.known(req.key) {
		return nil, false
	}
	ctx, cancel := context.WithCancel(parent)
	candidates := []netip.Addr{req.addr}
	if req.host != "" {
		lookup, done := context.WithTimeout(ctx, dialTimeout)
		ips, err := a.resolve(lookup, req.host)
		done()
		if err != nil {
			cancel()
			return nil, false
		}
		candidates = candidates[:0]
		for _, ip := range ips {
			candidates = append(candidates, ip.Unmap())
		}
	}
	g, ip, cc, ok := a.authorize(req, candidates)
	if !ok {
		cancel()
		return nil, false
	}
	dialer := net.Dialer{Timeout: dialTimeout}
	remote, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(int(req.port))))
	if err != nil {
		cancel()
		return nil, false
	}
	s := &stream{cancel: cancel, key: req.key, user: g, host: req.host, ip: ip, country: cc, client: req.client}
	m := a.register(s)
	if m == nil {
		cancel()
		_ = remote.Close()
		return nil, false
	}
	return &session{ctx: ctx, cancel: cancel, remote: remote, stream: s, meter: m}, true
}

// relay 双向转发直到任一方向结束或授权被撤销。client 为已读过请求头的读取端。
func (a *agent) relay(s *session, conn net.Conn, client io.Reader) {
	defer s.close(a)
	// 撤销授权时直接关闭两端，读写立即返回。
	stop := context.AfterFunc(s.ctx, func() {
		_ = conn.Close()
		_ = s.remote.Close()
	})
	defer stop()
	_ = conn.SetDeadline(time.Time{})
	var wg sync.WaitGroup
	wg.Go(func() {
		pipe(s.ctx, s.remote, client, conn, s.meter, true)
		s.cancel()
	})
	pipe(s.ctx, conn, s.remote, s.remote, s.meter, false)
	s.cancel()
	wg.Wait()
}

// handle 处理 Trojan 连接。认证或策略失败时直接关闭，不回送任何内容。
func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

// trojanKey 在不消费数据的前提下检查连接开头是否为已知订阅的 Trojan 请求。
// 遇到非十六进制字符立即判定为否，避免短 HTTP 请求等到握手超时。
func (a *agent) trojanKey(r *bufio.Reader) bool {
	const head = 58 // 56 位十六进制摘要 + CRLF
	for n := 1; n <= head; n++ {
		b, err := r.Peek(n)
		if err != nil {
			return false
		}
		c := b[n-1]
		switch {
		case n <= 56 && !isHex(c):
			return false
		case n == 57 && c != '\r', n == 58 && c != '\n':
			return false
		}
	}
	b, _ := r.Peek(56)
	var key [28]byte
	if _, err := hex.Decode(key[:], b); err != nil {
		return false
	}
	return a.known(key)
}

func (a *agent) handle(parent context.Context, conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	reader := bufio.NewReaderSize(conn, 4096)
	if a.site != nil && !a.trojanKey(reader) {
		a.site.serve(parent, conn, reader)
		return
	}
	req, err := readRequest(reader)
	if err != nil {
		return
	}
	if addr, err := netip.ParseAddrPort(conn.RemoteAddr().String()); err == nil {
		req.client = addr.Addr().Unmap()
	}
	if req.udp {
		if a.known(req.key) {
			a.trojanUDP(parent, conn, reader, req.key, req.client)
		}
		return
	}
	s, ok := a.open(parent, req)
	if !ok {
		return
	}
	a.relay(s, conn, reader)
}

// pipe 复制单向数据，计入订阅计数并按订阅限速。
func pipe(ctx context.Context, dst net.Conn, src io.Reader, srcConn net.Conn, m *meter, upload bool) {
	buf := make([]byte, 32<<10)
	for ctx.Err() == nil {
		_ = srcConn.SetReadDeadline(time.Now().Add(idleTimeout))
		n, err := src.Read(buf)
		if n > 0 {
			if m.wait(ctx, n) != nil {
				return
			}
			w, werr := dst.Write(buf[:n])
			m.add(int64(w), upload)
			if werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
