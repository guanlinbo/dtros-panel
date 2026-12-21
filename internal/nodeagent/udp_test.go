package nodeagent

import (
	"bufio"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"dtros.panel/backend/internal/nodes"
)

// udpEcho 在回环地址上回显 UDP 数据报。
func udpEcho(t *testing.T, ip string) netip.AddrPort {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(ip)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	go func() {
		buf := make([]byte, 65535)
		for {
			n, from, err := c.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			_, _ = c.WriteToUDPAddrPort(buf[:n], from)
		}
	}()
	return c.LocalAddr().(*net.UDPAddr).AddrPort()
}

// socksUDP 建立 SOCKS5 UDP 关联，user 为空时不认证。返回控制连接与中继地址。
func socksUDP(addr, user, pass string) (net.Conn, netip.AddrPort, byte) {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, netip.AddrPort{}, 0xfe
	}
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(c)
	var b [2]byte
	if user == "" {
		_, _ = c.Write([]byte{5, 1, 0})
		if _, err = io.ReadFull(r, b[:]); err != nil || b[1] != 0 {
			_ = c.Close()
			return nil, netip.AddrPort{}, 0xff
		}
	} else {
		_, _ = c.Write([]byte{5, 1, 2})
		if _, err = io.ReadFull(r, b[:]); err != nil || b[1] != 2 {
			_ = c.Close()
			return nil, netip.AddrPort{}, 0xff
		}
		msg := append([]byte{1, byte(len(user))}, user...)
		msg = append(append(msg, byte(len(pass))), pass...)
		_, _ = c.Write(msg)
		if _, err = io.ReadFull(r, b[:]); err != nil || b[1] != 0 {
			_ = c.Close()
			return nil, netip.AddrPort{}, 0xff
		}
	}
	_, _ = c.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
	var reply [10]byte
	if _, err = io.ReadFull(r, reply[:4]); err != nil || reply[1] != 0 {
		_ = c.Close()
		return nil, netip.AddrPort{}, reply[1]
	}
	var relay netip.AddrPort
	switch reply[3] {
	case 1:
		var raw [6]byte
		if _, err = io.ReadFull(r, raw[:]); err != nil {
			_ = c.Close()
			return nil, netip.AddrPort{}, 0xfe
		}
		relay = netip.AddrPortFrom(netip.AddrFrom4([4]byte(raw[:4])), binary.BigEndian.Uint16(raw[4:]))
	case 4:
		var raw [18]byte
		if _, err = io.ReadFull(r, raw[:]); err != nil {
			_ = c.Close()
			return nil, netip.AddrPort{}, 0xfe
		}
		relay = netip.AddrPortFrom(netip.AddrFrom16([16]byte(raw[:16])), binary.BigEndian.Uint16(raw[16:]))
	default:
		_ = c.Close()
		return nil, netip.AddrPort{}, 0xfe
	}
	if relay.Addr().IsUnspecified() {
		relay = netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), relay.Port())
	}
	_ = c.SetDeadline(time.Time{})
	return c, relay, 0
}

// udpPeer 是一个 UDP 关联的客户端套接字。中继以第一个数据报的来源为准，同一关联必须复用同一套接字。
type udpPeer struct{ conn *net.UDPConn }

func dialRelay(t *testing.T, relay netip.AddrPort) *udpPeer {
	t.Helper()
	u, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(relay))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = u.Close() })
	return &udpPeer{u}
}

func (p *udpPeer) send(header []byte, payload string, wait time.Duration) string {
	_, _ = p.conn.Write(append(header, payload...))
	_ = p.conn.SetReadDeadline(time.Now().Add(wait))
	buf := make([]byte, 65535)
	n, err := p.conn.Read(buf)
	if err != nil || n < 10 {
		return ""
	}
	return string(buf[10:n])
}

// exchange 向 IPv4 目标发送载荷并等待回包，失败返回空串。
func (p *udpPeer) exchange(dst netip.AddrPort, payload string, wait time.Duration) string {
	ip := dst.Addr().As4()
	return p.send(binary.BigEndian.AppendUint16(append([]byte{0, 0, 0, 1}, ip[:]...), dst.Port()), payload, wait)
}

// exchangeHost 以域名形式指定目标，验证节点解析后授权。
func (p *udpPeer) exchangeHost(host string, port uint16, payload string, wait time.Duration) string {
	header := append([]byte{0, 0, 0, 3, byte(len(host))}, host...)
	return p.send(binary.BigEndian.AppendUint16(header, port), payload, wait)
}

func TestBridgeUDP(t *testing.T) {
	f := setup(t, nil)
	echo := udpEcho(t, "127.0.0.1")
	blocked := udpEcho(t, "127.0.0.1")
	f.agent.cfg.Ports[echo.Port()] = true
	_, local, stop := f.start(t)
	defer stop()
	id := f.sub.String()
	if _, _, code := socksUDP(local, id, "wrong"); code != 0xff {
		t.Fatal("wrong bridge password accepted for UDP")
	}
	other := uuid(t).String()
	if _, _, code := socksUDP(local, other, f.agent.bridgePassword(other)); code != 2 {
		t.Fatalf("unknown subscription code = %d", code)
	}
	ctrl, relay, code := socksUDP(local, id, f.agent.bridgePassword(id))
	if code != 0 {
		t.Fatalf("associate code = %d", code)
	}
	defer func() { _ = ctrl.Close() }()
	peer := dialRelay(t, relay)
	if got := peer.exchange(echo, "datagram", 3*time.Second); got != "datagram" {
		t.Fatalf("udp echo = %q", got)
	}
	if got := peer.exchange(blocked, "nope", 500*time.Millisecond); got != "" {
		t.Fatal("datagram to unlisted port relayed")
	}
	// 域名目标：夹具解析器返回 127.0.0.1，第二次命中缓存。
	for i := 0; i < 2; i++ {
		if got := peer.exchangeHost("echo.example.test", echo.Port(), "named", 3*time.Second); got != "named" {
			t.Fatalf("udp to domain = %q", got)
		}
	}
	f.agent.mu.Lock()
	m := f.agent.meters[f.sub]
	f.agent.mu.Unlock()
	if want := int64(len("datagram") + 2*len("named")); m == nil || m.up.Load() != want || m.down.Load() != want {
		t.Fatalf("udp traffic not metered: %+v", m)
	}

	// 撤销订阅：关联随授权撤销关闭，控制连接被断开。
	cfg := f.panel.config
	cfg.Users = []nodes.Subscriber{}
	f.panel.set(cfg)
	if err := f.agent.syncConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	_ = ctrl.SetReadDeadline(time.Now().Add(3 * time.Second))
	var b [1]byte
	if _, err := ctrl.Read(b[:]); err == nil || isTimeout(err) {
		t.Fatal("association survived revocation")
	}
}

func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}

// TestTrojanUDP 以 Trojan CMD 3 帧在 TLS 流内收发 UDP，未列端口被丢弃，计入来源设备。
func TestTrojanUDP(t *testing.T) {
	f := setup(t, nil)
	echo := udpEcho(t, "127.0.0.1")
	blocked := udpEcho(t, "127.0.0.1")
	f.agent.cfg.Ports[echo.Port()] = true
	addr, _, stop := f.start(t)
	defer stop()
	conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	key := sha256.Sum224([]byte(f.cred))
	header := append([]byte(hex.EncodeToString(key[:])+"\r\n\x03\x01"), 0, 0, 0, 0, 0, 0, '\r', '\n')
	frame := func(dst netip.AddrPort, payload string) []byte {
		ip := dst.Addr().As4()
		b := binary.BigEndian.AppendUint16(append([]byte{1}, ip[:]...), dst.Port())
		b = binary.BigEndian.AppendUint16(b, uint16(len(payload)))
		return append(append(b, '\r', '\n'), payload...)
	}
	_, _ = conn.Write(append(append(header, frame(blocked, "drop")...), frame(echo, "trojan-udp")...))
	// 回包帧：ATYP(1) IPv4(4) 端口(2) 长度(2) CRLF(2) 载荷。
	reply := make([]byte, 11+len("trojan-udp"))
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatal(err)
	}
	if got := string(reply[11:]); got != "trojan-udp" || binary.BigEndian.Uint16(reply[5:7]) != echo.Port() {
		t.Fatalf("trojan udp reply %q from port %d", got, binary.BigEndian.Uint16(reply[5:7]))
	}
	f.agent.mu.Lock()
	var devices int
	for s := range f.agent.active {
		if s.udp && s.client.IsValid() {
			devices++
		}
	}
	f.agent.mu.Unlock()
	if devices != 1 {
		t.Fatalf("trojan udp association not registered with client address: %d", devices)
	}
}
