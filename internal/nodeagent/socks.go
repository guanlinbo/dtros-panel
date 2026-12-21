package nodeagent

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"time"

	"dtros.panel/backend/internal/nodes"
)

// 本地 SOCKS5 桥接只监听回环地址，供 sing-box 按 auth_user 把已认证用户的连接交回节点进程。
// 用户名为订阅 ID，密码由进程启动时生成的随机密钥派生，sing-box 配置之外无从得知。

const (
	socksVersion = 5
	socksUserPW  = 2
	socksNoAuth  = 0xff
)

func (a *agent) bridgePassword(id string) string {
	mac := hmac.New(sha256.New, a.secret[:])
	mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))
}

func readString(r io.Reader) (string, error) {
	var n [1]byte
	if _, err := io.ReadFull(r, n[:]); err != nil || n[0] == 0 {
		return "", errHandshake
	}
	b := make([]byte, n[0])
	if _, err := io.ReadFull(r, b); err != nil {
		return "", errHandshake
	}
	return string(b), nil
}

// socksAuth 完成 RFC 1928 方法协商与 RFC 1929 用户名密码认证，返回订阅 ID。
func (a *agent) socksAuth(r io.Reader, w io.Writer) (nodes.ID, bool) {
	var id nodes.ID
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil || head[0] != socksVersion || head[1] == 0 {
		return id, false
	}
	methods := make([]byte, head[1])
	if _, err := io.ReadFull(r, methods); err != nil {
		return id, false
	}
	offered := false
	for _, m := range methods {
		offered = offered || m == socksUserPW
	}
	if !offered {
		_, _ = w.Write([]byte{socksVersion, socksNoAuth})
		return id, false
	}
	if _, err := w.Write([]byte{socksVersion, socksUserPW}); err != nil {
		return id, false
	}
	var ver [1]byte
	if _, err := io.ReadFull(r, ver[:]); err != nil || ver[0] != 1 {
		return id, false
	}
	user, err := readString(r)
	if err != nil {
		return id, false
	}
	pass, err := readString(r)
	if err != nil {
		return id, false
	}
	ok := id.Scan(user) == nil && id.Valid && hmac.Equal([]byte(pass), []byte(a.bridgePassword(user)))
	status := byte(1)
	if ok {
		status = 0
	}
	if _, err = w.Write([]byte{1, status}); err != nil {
		return id, false
	}
	return id, ok
}

func socksReply(w io.Writer, code byte) error {
	_, err := w.Write([]byte{socksVersion, code, 0, 1, 0, 0, 0, 0, 0, 0})
	return err
}

// keyFor 按订阅 ID 查找当前快照中的凭证摘要。
func (a *agent) keyFor(id nodes.ID) ([28]byte, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.live == nil {
		return [28]byte{}, false
	}
	key, ok := a.live.keys[id]
	return key, ok
}

// bridge 处理来自 sing-box 的本地 SOCKS5 CONNECT 与 UDP ASSOCIATE。BIND 不支持。
func (a *agent) bridge(parent context.Context, conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	reader := bufio.NewReaderSize(conn, 4096)
	id, ok := a.socksAuth(reader, conn)
	if !ok {
		return
	}
	var head [4]byte
	if _, err := io.ReadFull(reader, head[:]); err != nil || head[0] != socksVersion || head[2] != 0 {
		return
	}
	if head[1] != 1 && head[1] != 3 {
		_ = socksReply(conn, 7)
		return
	}
	var req request
	// UDP ASSOCIATE 的地址是客户端提示，常为 0.0.0.0:0，端口为 0 时也接受。
	if err := readAddress(reader, head[3], &req); err != nil && (head[1] != 3 || req.port != 0 || !errors.Is(err, errPortZero)) {
		_ = socksReply(conn, 8)
		return
	}
	key, ok := a.keyFor(id)
	if !ok {
		_ = socksReply(conn, 2)
		return
	}
	if head[1] == 3 {
		// 请求中的客户端地址只是提示，以第一个数据报的来源为准。
		a.associate(parent, conn, key)
		return
	}
	req.key = key
	s, ok := a.open(parent, req)
	if !ok {
		_ = socksReply(conn, 2)
		return
	}
	if socksReply(conn, 0) != nil {
		s.close(a)
		return
	}
	a.relay(s, conn, reader)
}
