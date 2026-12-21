// Package nodes 实现节点管理、节点协议、访问路由发布和流量结算。
package nodes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/platform/keys"
)

type ID = auth.ID

// Options 为节点令牌有效天数与心跳超时秒数，零值取默认 365 天与 120 秒。
// 节点每 15 秒心跳一次，超时至少 45 秒，避免一次丢包即判离线。
type Options struct {
	TokenDays      int32
	OfflineSeconds int32
}

const (
	defaultTokenDays      = 365
	defaultOfflineSeconds = 120
)

func (o Options) withDefaults() Options {
	if o.TokenDays == 0 {
		o.TokenDays = defaultTokenDays
	}
	if o.OfflineSeconds == 0 {
		o.OfflineSeconds = defaultOfflineSeconds
	}
	return o
}

type Service struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	admin *auth.Service
	ring  *keys.Ring
	now   func() time.Time
	opts  Options
}

func New(pool *pgxpool.Pool, admin *auth.Service, ring *keys.Ring, opts Options) *Service {
	return &Service{pool, db.New(pool), admin, ring, time.Now, opts.withDefaults()}
}

func (s *Service) tx(ctx context.Context, fn func(*db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(s.q.WithTx(tx)) })
}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.NotFound
	}
	return err
}

func digest(raw string) []byte { d := sha256.Sum256([]byte(raw)); return d[:] }

func token() string { return "node_" + rand.Text() + rand.Text() }

// Credential 由订阅密钥 ID 派生代理凭证。节点与客户端获得同一值，密钥轮换即失效。
func Credential(ring *keys.Ring, keyID ID) string {
	return base64.RawURLEncoding.EncodeToString(ring.MAC("proxy-credential", keyID.String()))
}

type NewNode struct {
	Name          string   `json:"name"`
	Region        string   `json:"region"`
	Endpoint      string   `json:"endpoint"`
	Tags          []string `json:"tags"`
	MultiplierBps int64    `json:"multiplier_bps"`
}

func printable(s string, limit int) bool {
	return len(s) > 0 && len(s) <= limit && strings.IndexFunc(s, func(r rune) bool { return r < 32 || r == 127 }) < 0
}

func (n NewNode) valid() bool {
	if !printable(n.Name, 64) || !Country(n.Region) || !printable(n.Endpoint, 255) || len(n.Tags) > 20 || n.MultiplierBps < 0 || n.MultiplierBps > 1_000_000 {
		return false
	}
	for _, t := range n.Tags {
		if !printable(t, 32) {
			return false
		}
	}
	return true
}

type Created struct {
	ID    ID     `json:"id"`
	Token string `json:"token"`
}

// AddNode 新建离线节点并签发凭证。令牌只在此返回一次。
func (s *Service) AddNode(ctx context.Context, a auth.Actor, proof auth.Approval, n NewNode) (Created, error) {
	var out Created
	if n.Tags == nil {
		n.Tags = []string{}
	}
	if !n.valid() {
		return out, auth.Invalid
	}
	err := s.admin.Manage(ctx, a, proof, "nodes.manage", "node.create", func(q *db.Queries) (string, error) {
		id, err := q.AddNode(ctx, db.AddNodeParams{Name: n.Name, Region: n.Region, Tags: n.Tags, Endpoint: n.Endpoint, MultiplierBps: n.MultiplierBps})
		if err != nil {
			return "", err
		}
		out = Created{id, token()}
		return id.String(), q.AddNodeCredential(ctx, db.AddNodeCredentialParams{NodeID: id, Digest: digest(out.Token), Days: s.opts.TokenDays})
	})
	return out, err
}

// Rotate 撤销节点全部凭证并签发新令牌。
func (s *Service) Rotate(ctx context.Context, a auth.Actor, proof auth.Approval, id ID) (Created, error) {
	out := Created{ID: id}
	err := s.admin.Manage(ctx, a, proof, "nodes.manage", "node.rotate", func(q *db.Queries) (string, error) {
		if _, err := q.LockNode(ctx, id); err != nil {
			return "", missing(err)
		}
		if err := q.RevokeNodeCredentials(ctx, id); err != nil {
			return "", err
		}
		out.Token = token()
		return id.String(), q.AddNodeCredential(ctx, db.AddNodeCredentialParams{NodeID: id, Digest: digest(out.Token), Days: s.opts.TokenDays})
	})
	return out, err
}

func (s *Service) Configure(ctx context.Context, a auth.Actor, proof auth.Approval, id ID, maintenance bool, multiplier int64) error {
	if multiplier < 0 || multiplier > 1_000_000 {
		return auth.Invalid
	}
	return s.admin.Manage(ctx, a, proof, "nodes.manage", "node.configure", func(q *db.Queries) (string, error) {
		if _, err := q.LockNode(ctx, id); err != nil {
			return "", missing(err)
		}
		return id.String(), q.SetNodeMode(ctx, db.SetNodeModeParams{ID: id, MultiplierBps: multiplier, Maintenance: maintenance})
	})
}

// Member 增减节点组成员。已售套餐版本的节点组快照不变，成员变化即时影响节点授权。
func (s *Service) Member(ctx context.Context, a auth.Actor, proof auth.Approval, group, node ID, add bool) error {
	action := "group.member_remove"
	if add {
		action = "group.member_add"
	}
	return s.admin.Manage(ctx, a, proof, "nodes.manage", action, func(q *db.Queries) (string, error) {
		if _, err := q.LockGroup(ctx, group); err != nil {
			return "", missing(err)
		}
		if _, err := q.LockNode(ctx, node); err != nil {
			return "", missing(err)
		}
		target := group.String() + "/" + node.String()
		if add {
			return target, q.AddMember(ctx, db.AddMemberParams{NodeID: node, GroupID: group})
		}
		n, err := q.DropMember(ctx, db.DropMemberParams{NodeID: node, GroupID: group})
		if err == nil && n == 0 {
			err = auth.NotFound
		}
		return target, err
	})
}

// AdminNode 是管理端节点行，附带节点自报的协议端点（不含混淆密码与 REALITY 参数）。
type AdminNode struct {
	db.AdminNodesRow
	Protocols []NodeProtocol `json:"protocols"`
}

// NodeProtocol 为管理端展示的端点摘要。
type NodeProtocol struct {
	Protocol   string             `json:"protocol"`
	Host       string             `json:"host"`
	Port       int32              `json:"port"`
	ServerName string             `json:"server_name"`
	ReportedAt pgtype.Timestamptz `json:"reported_at"`
}

func (s *Service) Nodes(ctx context.Context, a auth.Actor, cursor ID) ([]AdminNode, error) {
	if err := s.admin.Check(ctx, a, "nodes.manage"); err != nil {
		return nil, err
	}
	rows, err := s.q.AdminNodes(ctx, cursor)
	if err != nil {
		return nil, err
	}
	ids := make([]ID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	endpoints, err := s.q.AdminNodeEndpoints(ctx, ids)
	if err != nil {
		return nil, err
	}
	byNode := map[ID][]NodeProtocol{}
	for _, e := range endpoints {
		byNode[e.NodeID] = append(byNode[e.NodeID], NodeProtocol{Protocol: e.Protocol, Host: e.Host, Port: e.Port, ServerName: e.ServerName, ReportedAt: e.ReportedAt})
	}
	out := make([]AdminNode, len(rows))
	for i, r := range rows {
		out[i] = AdminNode{AdminNodesRow: r, Protocols: byNode[r.ID]}
		if out[i].Protocols == nil {
			out[i].Protocols = []NodeProtocol{}
		}
	}
	return out, nil
}

// Authenticate 校验节点令牌。未知、过期和已撤销的令牌统一拒绝。
func (s *Service) Authenticate(ctx context.Context, header string) (db.Node, error) {
	raw, ok := strings.CutPrefix(header, "Node ")
	if !ok || !strings.HasPrefix(raw, "node_") || len(raw) > 128 {
		return db.Node{}, auth.Denied
	}
	n, err := s.q.NodeByToken(ctx, digest(raw))
	if errors.Is(err, pgx.ErrNoRows) {
		return n, auth.Denied
	}
	return n, err
}

func (s *Service) Heartbeat(ctx context.Context, n db.Node, load int32, connections int64) error {
	if load < 0 || load > 10000 || connections < 0 {
		return auth.Invalid
	}
	return s.tx(ctx, func(q *db.Queries) error {
		if err := q.Beat(ctx, n.ID); err != nil {
			return err
		}
		return q.AddSample(ctx, db.AddSampleParams{NodeID: n.ID, LoadBps: load, Connections: connections})
	})
}

type User struct {
	SubscriptionID ID     `json:"subscription_id"`
	Credential     string `json:"credential"`
	DeviceLimit    int64  `json:"device_limit"`
	RateBps        int64  `json:"rate_bps,string"`
}

// Users 列出节点当前应放行的订阅。维护中的节点不服务任何订阅。
func (s *Service) Users(ctx context.Context, n db.Node) ([]User, error) {
	out := []User{}
	if n.Status == "maintenance" {
		return out, nil
	}
	rows, err := s.q.NodeUsers(ctx, n.ID)
	for _, r := range rows {
		out = append(out, User{r.SubscriptionID, Credential(s.ring, r.KeyID), r.DeviceLimit, r.RateBps})
	}
	return out, err
}

// Sweep 把心跳超时的节点置为离线，并预建流量分区。
func (s *Service) Sweep(ctx context.Context) error {
	if _, err := s.q.MarkOffline(ctx, s.opts.OfflineSeconds); err != nil {
		return err
	}
	_, err := s.q.EnsurePartitions(ctx, 2)
	return err
}
