package nodes

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"dtros.panel/backend/internal/protocol"
)

// Subscriber 补充节点在本地执行套餐版本规则和到期断开所需的信息。
type Subscriber struct {
	User
	VersionID ID                 `json:"version_id"`
	ExpiresAt pgtype.Timestamptz `json:"expires_at"`
}

type NodeConfig struct {
	NodeID  ID           `json:"node_id"`
	Users   []Subscriber `json:"users"`
	Routing []Snapshot   `json:"routing"`
}

func (s *Service) Config(ctx context.Context, id ID) (NodeConfig, error) {
	out := NodeConfig{NodeID: id, Users: []Subscriber{}}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		view := *s
		view.q = s.q.WithTx(tx)
		node, err := view.q.SnapshotNode(ctx, id)
		if err != nil {
			return err
		}
		if node.Status != "maintenance" {
			rows, err := view.q.NodeUsers(ctx, id)
			if err != nil {
				return err
			}
			for _, r := range rows {
				out.Users = append(out.Users, Subscriber{
					User:      User{SubscriptionID: r.SubscriptionID, Credential: Credential(s.ring, r.KeyID), DeviceLimit: r.DeviceLimit, RateBps: r.RateBps},
					VersionID: r.VersionID, ExpiresAt: r.ExpiresAt,
				})
			}
		}
		out.Routing, err = view.Routing(ctx, node)
		return err
	})
	return out, err
}

// VLESSUUID 见 protocol.VLESSUUID，保留在此供节点程序调用。
func VLESSUUID(credential string) string { return protocol.VLESSUUID(credential) }
