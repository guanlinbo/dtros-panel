package nodeagent

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

// UDP 转发：sing-box 把已认证用户的 UDP 经本地 SOCKS5 UDP ASSOCIATE（RFC 1928 第 7 节）交回节点；
// Trojan 客户端以 CMD 3 在 TLS 流内按帧传送（ATYP 地址 端口 长度 CRLF 载荷）。两者共用逐包授权与计量。
// 每个数据报按目标逐一执行端口白名单、公网地址检查与路由策略，计量并限速；只接收已发送过的目标地址的回包。
// 关联的生命周期跟随 SOCKS5 控制连接，授权撤销、到期或设备超额时随流一起关闭。

const (
	maxDatagram    = 65507
	udpIdleTimeout = 5 * time.Minute
	resolveTTL     = time.Minute
)

type resolved struct {
	ips     []netip.Addr
	expires time.Time
}

// association 是一个 UDP 关联的转发状态。
type association struct {
	a   *agent
	s   *stream
	m   *meter
	out *net.UDPConn
	// reply 把目标回包交回客户端；local 与 client 仅 SOCKS5 关联使用。
	reply func(from netip.AddrPort, payload []byte) error
	local *net.UDPConn

	mu     sync.Mutex
	client netip.AddrPort // sing-box 侧发送地址，以第一个数据报为准
	peers  map[netip.AddrPort]bool
	names  map[string]resolved
	last   time.Time
}

// parseDatagram 解析 SOCKS5 UDP 请求头，返回目标与载荷。不支持分片。
func parseDatagram(b []byte) (request, []byte, error) {
	var req request
	if len(b) < 4 || b[0] != 0 || b[1] != 0 || b[2] != 0 {
		return req, nil, errHandshake
	}
	r := &sliceReader{b: b[4:]}
	if err := readAddress(r, b[3], &req); err != nil {
		return req, nil, err
	}
	return req, r.b, nil
}

type sliceReader struct{ b []byte }

func (r *sliceReader) Read(p []byte) (int, error) {
	if len(r.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.b)
	r.b = r.b[n:]
	return n, nil
}

// datagramHeader 生成回包的 SOCKS5 UDP 头，来源以 IP 表示。
func datagramHeader(src netip.AddrPort) []byte {
	ip := src.Addr().Unmap()
	h := []byte{0, 0, 0, 1}
	if ip.Is6() {
		h[3] = 4
	}
	h = append(h, ip.AsSlice()...)
	return binary.BigEndian.AppendUint16(h, src.Port())
}

func (u *association) touch() {
	u.mu.Lock()
	u.last = time.Now()
	u.mu.Unlock()
}

// lookup 解析域名，短时缓存，避免每个数据报都查询 DNS。
func (u *association) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	u.mu.Lock()
	r, ok := u.names[host]
	u.mu.Unlock()
	if ok && time.Now().Before(r.expires) {
		return r.ips, nil
	}
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	ips, err := u.a.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	for i := range ips {
		ips[i] = ips[i].Unmap()
	}
	u.mu.Lock()
	if len(u.names) > 256 {
		clear(u.names)
	}
	u.names[host] = resolved{ips: ips, expires: time.Now().Add(resolveTTL)}
	u.mu.Unlock()
	return ips, nil
}

// forward 对单个数据报执行端口白名单、解析、公网与策略检查，通过后计量限速并发出。ctx 结束时返回 false。
func (u *association) forward(ctx context.Context, req request, payload []byte) bool {
	if !u.a.cfg.Ports[req.port] {
		return true
	}
	candidates := []netip.Addr{req.addr.Unmap()}
	if req.host != "" {
		var err error
		if candidates, err = u.lookup(ctx, req.host); err != nil {
			return true
		}
	}
	req.key = u.s.key
	g, ip, _, ok := u.a.authorize(req, candidates)
	if !ok || g != u.s.user {
		return true
	}
	if u.m.wait(ctx, len(payload)) != nil {
		return false
	}
	dst := netip.AddrPortFrom(ip, req.port)
	u.mu.Lock()
	if len(u.peers) < 4096 {
		u.peers[dst] = true
	}
	u.mu.Unlock()
	if _, err := u.out.WriteToUDPAddrPort(payload, dst); err == nil {
		u.m.add(int64(len(payload)), true)
		u.touch()
	}
	return true
}

// upstream 读取 sing-box 发来的 SOCKS5 数据报，只接受回环上第一个来源。
func (u *association) upstream(ctx context.Context) {
	buf := make([]byte, maxDatagram+512)
	for {
		n, from, err := u.local.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		if !from.Addr().Unmap().IsLoopback() {
			continue
		}
		u.mu.Lock()
		if !u.client.IsValid() {
			u.client = from
		}
		same := from == u.client
		u.mu.Unlock()
		if !same {
			continue
		}
		req, payload, err := parseDatagram(buf[:n])
		if err != nil {
			continue
		}
		if !u.forward(ctx, req, payload) {
			return
		}
	}
}

// socksReply 把回包加上 SOCKS5 UDP 头发给 sing-box。
func (u *association) socksReply(from netip.AddrPort, payload []byte) error {
	u.mu.Lock()
	client := u.client
	u.mu.Unlock()
	if !client.IsValid() {
		return errHandshake
	}
	_, err := u.local.WriteToUDPAddrPort(append(datagramHeader(from), payload...), client)
	return err
}

// downstream 把目标回包转回 sing-box，只接收已发送过的目标地址。
func (u *association) downstream(ctx context.Context) {
	buf := make([]byte, maxDatagram)
	for {
		n, from, err := u.out.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		u.mu.Lock()
		known := u.peers[from]
		u.mu.Unlock()
		if !known {
			continue
		}
		if u.m.wait(ctx, n) != nil {
			return
		}
		if err = u.reply(from, buf[:n]); err == nil {
			u.m.add(int64(n), false)
			u.touch()
		}
	}
}

// openAssociation 登记一条 UDP 流并打开出站套接字。失败时返回 nil，调用方负责回复客户端。
func (a *agent) openAssociation(parent context.Context, key [28]byte, client netip.Addr) (*association, context.Context, context.CancelFunc) {
	a.mu.Lock()
	var g grant
	ok := a.live != nil
	if ok {
		g, ok = a.live.users[key]
	}
	a.mu.Unlock()
	if !ok {
		return nil, nil, nil
	}
	ctx, cancel := context.WithCancel(parent)
	s := &stream{cancel: cancel, key: key, user: g, udp: true, client: client}
	m := a.register(s)
	if m == nil {
		cancel()
		return nil, nil, nil
	}
	out, err := net.ListenUDP("udp", nil)
	if err != nil {
		a.unregister(s)
		cancel()
		return nil, nil, nil
	}
	return &association{a: a, s: s, m: m, out: out, peers: map[netip.AddrPort]bool{}, names: map[string]resolved{}, last: time.Now()}, ctx, cancel
}

// abort 在关联开始运行前释放资源。
func (u *association) abort(cancel context.CancelFunc) {
	_ = u.out.Close()
	u.a.unregister(u.s)
	cancel()
}

// run 运行关联直到上行结束、授权撤销或空闲超时，结束时关闭全部资源。closers 一并关闭以打断阻塞读。
func (u *association) run(ctx context.Context, cancel context.CancelFunc, upstream func(), closers ...io.Closer) {
	stop := context.AfterFunc(ctx, func() {
		_ = u.out.Close()
		for _, c := range closers {
			_ = c.Close()
		}
	})
	defer stop()
	defer u.a.unregister(u.s)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() { upstream(); cancel() })
	wg.Go(func() { u.downstream(ctx); cancel() })
	idle := time.NewTicker(time.Minute)
	defer idle.Stop()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-idle.C:
			u.mu.Lock()
			quiet := time.Since(u.last) > udpIdleTimeout
			u.mu.Unlock()
			if quiet {
				cancel()
			}
		}
	}
}

// associate 处理 SOCKS5 UDP ASSOCIATE：回复本地中继地址，控制连接关闭即结束。
func (a *agent) associate(parent context.Context, conn net.Conn, key [28]byte) {
	u, ctx, cancel := a.openAssociation(parent, key, netip.Addr{})
	if u == nil {
		_ = socksReply(conn, 2)
		return
	}
	local, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		_ = socksReply(conn, 1)
		u.abort(cancel)
		return
	}
	u.local, u.reply = local, u.socksReply
	port := local.LocalAddr().(*net.UDPAddr).Port
	if _, err = conn.Write(binary.BigEndian.AppendUint16([]byte{socksVersion, 0, 0, 1, 127, 0, 0, 1}, uint16(port))); err != nil {
		_ = local.Close()
		u.abort(cancel)
		return
	}
	_ = conn.SetDeadline(time.Time{})
	u.run(ctx, cancel, func() {
		// 控制连接关闭即结束关联。
		go func() { _, _ = io.Copy(io.Discard, conn); cancel() }()
		u.upstream(ctx)
	}, local, conn)
}

// trojanUDP 处理 Trojan CMD 3：在 TLS 流内读写 UDP 帧。r 为已读过请求头的读取端。
func (a *agent) trojanUDP(parent context.Context, conn net.Conn, r io.Reader, key [28]byte, client netip.Addr) {
	u, ctx, cancel := a.openAssociation(parent, key, client)
	if u == nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})
	var write sync.Mutex
	u.reply = func(from netip.AddrPort, payload []byte) error {
		frame := datagramHeader(from)[3:]
		frame = binary.BigEndian.AppendUint16(frame, uint16(len(payload)))
		frame = append(append(frame, '\r', '\n'), payload...)
		write.Lock()
		defer write.Unlock()
		_, err := conn.Write(frame)
		return err
	}
	u.run(ctx, cancel, func() {
		buf := make([]byte, maxDatagram)
		for {
			var atyp [1]byte
			if _, err := io.ReadFull(r, atyp[:]); err != nil {
				return
			}
			var req request
			if readAddress(r, atyp[0], &req) != nil {
				return
			}
			var size [2]byte
			if _, err := io.ReadFull(r, size[:]); err != nil || crlf(r) != nil {
				return
			}
			n := int(binary.BigEndian.Uint16(size[:]))
			if n > maxDatagram {
				return
			}
			if _, err := io.ReadFull(r, buf[:n]); err != nil {
				return
			}
			if !u.forward(ctx, req, buf[:n]) {
				return
			}
		}
	}, conn)
}
