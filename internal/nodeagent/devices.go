package nodeagent

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"dtros.panel/backend/internal/nodes"
)

// 设备限额：同一订阅在本节点同时活动的客户端来源 IP 数不得超过套餐 device_limit，各协议合计。
// Trojan 连接在准入时判定；sing-box 承载的协议丢失了来源地址，由本地 Clash API 轮询连接表事后关闭超额连接。
// 同一 NAT 后的多台设备计为一台；客户端换网时旧连接关闭前新地址可能被拒。

// clashAPI 是 sing-box 本地控制接口，只监听回环地址并使用进程随机密钥。
type clashAPI struct {
	addr, secret string
}

type clashConnection struct {
	ID       string   `json:"id"`
	Chains   []string `json:"chains"`
	Start    string   `json:"start"`
	Metadata struct {
		SourceIP string `json:"sourceIP"`
	} `json:"metadata"`
}

// boxConnection 是 sing-box 中已归属到订阅的一条连接。
type boxConnection struct {
	id     string
	client netip.Addr
	start  time.Time
}

func (c clashAPI) request(ctx context.Context, method, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.addr+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	// 本地回环接口，不经过任何代理。
	return (&http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 2 * time.Second}).Do(req)
}

// connections 读取 sing-box 连接表，按出站标签归属订阅。
func (c clashAPI) connections(ctx context.Context) (map[nodes.ID][]boxConnection, error) {
	resp, err := c.request(ctx, http.MethodGet, "/connections")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errHandshake
	}
	var body struct {
		Connections []clashConnection `json:"connections"`
	}
	if err = json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 64<<20)).Decode(&body); err != nil {
		return nil, err
	}
	out := map[nodes.ID][]boxConnection{}
	for _, conn := range body.Connections {
		if len(conn.Chains) == 0 {
			continue
		}
		raw, ok := strings.CutPrefix(conn.Chains[len(conn.Chains)-1], outboundPrefix)
		if !ok {
			continue
		}
		var id nodes.ID
		ip, err := netip.ParseAddr(conn.Metadata.SourceIP)
		if id.Scan(raw) != nil || err != nil {
			continue
		}
		start, _ := time.Parse(time.RFC3339Nano, conn.Start)
		out[id] = append(out[id], boxConnection{id: conn.ID, client: ip.Unmap(), start: start})
	}
	return out, nil
}

func (c clashAPI) close(ctx context.Context, id string) {
	if resp, err := c.request(ctx, http.MethodDelete, "/connections/"+id); err == nil {
		_ = resp.Body.Close()
	}
}

// devicesLocked 返回订阅在本节点的活动来源 IP：Trojan 活动连接与最近一次 sing-box 连接表合计。调用方持有 a.mu。
func (a *agent) devicesLocked(id nodes.ID) map[netip.Addr]struct{} {
	set := map[netip.Addr]struct{}{}
	for s := range a.active {
		if s.user.id == id && s.client.IsValid() {
			set[s.client] = struct{}{}
		}
	}
	for ip := range a.boxDevices[id] {
		set[ip] = struct{}{}
	}
	return set
}

// admitLocked 判断新连接的来源 IP 能否计入设备限额。调用方持有 a.mu。
func (a *agent) admitLocked(g grant, client netip.Addr) bool {
	if !client.IsValid() || g.devices <= 0 {
		return true
	}
	set := a.devicesLocked(g.id)
	if _, ok := set[client]; ok {
		return true
	}
	return int64(len(set)) < g.devices
}

// enforceDevices 读取 sing-box 连接表，按来源 IP 首次出现的先后保留不超过限额的设备，关闭其余连接。
func (a *agent) enforceDevices(ctx context.Context) {
	if a.clash == nil {
		return
	}
	table, err := a.clash.connections(ctx)
	if err != nil {
		return
	}
	var excess []string
	a.mu.Lock()
	limits := map[nodes.ID]int64{}
	if a.live != nil {
		for _, g := range a.live.users {
			limits[g.id] = g.devices
		}
	}
	next := make(map[nodes.ID]map[netip.Addr]struct{}, len(table))
	for id, conns := range table {
		limit, ok := limits[id]
		if !ok {
			// 已撤销的订阅由桥接拒绝新连接、由授权撤销关闭旧连接，这里不重复处理。
			continue
		}
		// Trojan 已准入的设备优先保留，其余按首次出现时间排序。
		allowed := map[netip.Addr]struct{}{}
		for s := range a.active {
			if s.user.id == id && s.client.IsValid() {
				allowed[s.client] = struct{}{}
			}
		}
		first := map[netip.Addr]time.Time{}
		for _, c := range conns {
			if t, ok := first[c.client]; !ok || c.start.Before(t) {
				first[c.client] = c.start
			}
		}
		order := make([]netip.Addr, 0, len(first))
		for ip := range first {
			order = append(order, ip)
		}
		slices.SortFunc(order, func(x, y netip.Addr) int {
			if c := first[x].Compare(first[y]); c != 0 {
				return c
			}
			return x.Compare(y)
		})
		kept := map[netip.Addr]struct{}{}
		for _, ip := range order {
			if _, ok := allowed[ip]; ok || int64(len(allowed)) < limit {
				allowed[ip] = struct{}{}
				kept[ip] = struct{}{}
			}
		}
		for _, c := range conns {
			if _, ok := kept[c.client]; !ok {
				excess = append(excess, c.id)
			}
		}
		next[id] = kept
	}
	a.boxDevices = next
	a.mu.Unlock()
	for _, id := range excess {
		a.clash.close(ctx, id)
	}
}

// freeLoopbackPort 取得一个当前空闲的回环端口供 sing-box 控制接口使用。
func freeLoopbackPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port, nil
}
