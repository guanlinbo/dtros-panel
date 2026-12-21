package nodes

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

// 同一节点同时有效的凭证上限。安装或换发未确认时新旧并存，超过上限需管理员轮换。
const maxNodeCredentials = 4

// held 锁定节点后复核请求凭证仍有效。认证与加锁之间可能被管理员轮换撤销，
// 撤销后的旧令牌不得再换发新令牌或反过来撤销新令牌。
func held(ctx context.Context, q *db.Queries, n db.Node, raw string) error {
	if _, err := q.LockNode(ctx, n.ID); err != nil {
		return missing(err)
	}
	current, err := q.NodeByToken(ctx, digest(raw))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && current.ID != n.ID) {
		return auth.Denied
	}
	return err
}

// Renewed 是节点自助换发的新令牌，只返回一次。
type Renewed struct {
	Token string `json:"token"`
}

// Renew 由节点用现有凭证换发新令牌。旧凭证此时仍有效，节点持久化新令牌后调用 Confirm 撤销其余凭证，
// 中途失败可用旧令牌重试。安装命令中的令牌因此在安装完成后失效。
func (s *Service) Renew(ctx context.Context, n db.Node, header string) (Renewed, error) {
	var out Renewed
	raw, ok := strings.CutPrefix(header, "Node ")
	if !ok {
		return out, auth.Denied
	}
	err := s.tx(ctx, func(q *db.Queries) error {
		if err := held(ctx, q, n, raw); err != nil {
			return err
		}
		count, err := q.CountNodeCredentials(ctx, n.ID)
		if err != nil {
			return err
		}
		if count >= maxNodeCredentials {
			return auth.Conflict
		}
		out.Token = token()
		return q.AddNodeCredential(ctx, db.AddNodeCredentialParams{NodeID: n.ID, Digest: digest(out.Token), Days: s.opts.TokenDays})
	})
	return out, err
}

// Confirm 保留本次请求所用凭证并撤销该节点其余全部凭证。
func (s *Service) Confirm(ctx context.Context, n db.Node, header string) error {
	raw, ok := strings.CutPrefix(header, "Node ")
	if !ok {
		return auth.Denied
	}
	return s.tx(ctx, func(q *db.Queries) error {
		if err := held(ctx, q, n, raw); err != nil {
			return err
		}
		_, err := q.RevokeOtherNodeCredentials(ctx, db.RevokeOtherNodeCredentialsParams{NodeID: n.ID, Digest: digest(raw)})
		return err
	})
}
