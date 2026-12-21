package subscription

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

func digest(raw string) []byte { d := sha256.Sum256([]byte(raw)); return d[:] }

func (s *Service) Key(ctx context.Context, user, id ID, rotate bool) (string, error) {
	var raw string
	err := s.tx(ctx, func(q *db.Queries) error {
		row, err := lock(ctx, q, user, id)
		if err != nil {
			return err
		}
		if err = q.EndKeys(ctx, id); err != nil {
			return err
		}
		if !rotate {
			return record(ctx, q, row, "key_revoked")
		}
		now, err := q.DBTime(ctx)
		if err != nil {
			return err
		}
		if row.State != "active" || elapsed(row, now.Time) || row.StartsAt.Time.After(now.Time) {
			return auth.Conflict
		}
		b := make([]byte, 32)
		rand.Read(b)
		raw = base64.RawURLEncoding.EncodeToString(b)
		if err = q.AddKey(ctx, db.AddKeyParams{SubscriptionID: id, Digest: digest(raw)}); err != nil {
			return err
		}
		return record(ctx, q, row, "key_rotated")
	})
	if err != nil {
		return "", err
	}
	return raw, nil
}

func (s *Service) RenameDevice(ctx context.Context, user, sub, device ID, raw string) error {
	label, err := auth.DeviceLabel(raw)
	if err != nil {
		return err
	}
	n, err := s.q.RenameSubscriptionDevice(ctx, db.RenameSubscriptionDeviceParams{ID: device, SubscriptionID: sub, UserID: user, DeviceLabel: label})
	if err == nil && n == 0 {
		return auth.NotFound
	}
	return err
}

func (s *Service) Drop(ctx context.Context, user, id, device ID) error {
	if !device.Valid {
		return auth.Invalid
	}
	return s.tx(ctx, func(q *db.Queries) error {
		row, err := lock(ctx, q, user, id)
		if err != nil {
			return err
		}
		n, err := q.DropDevice(ctx, db.DropDeviceParams{SubscriptionID: id, ID: device})
		if err != nil {
			return err
		}
		if n == 0 {
			return auth.NotFound
		}
		return record(ctx, q, row, "device_revoked")
	})
}

func bind(ctx context.Context, q *db.Queries, id ID, device string, limit int64) (ID, error) {
	fp := digest(id.String() + "/" + device)
	d, err := q.FindDevice(ctx, db.FindDeviceParams{SubscriptionID: id, Fingerprint: fp})
	if err == nil {
		if d.RevokedAt.Valid {
			return d.ID, auth.Forbidden
		}
		return d.ID, q.TouchDevice(ctx, d.ID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ID{}, err
	}
	count, err := q.CountDevices(ctx, id)
	if err != nil {
		return ID{}, err
	}
	if count >= limit {
		return ID{}, auth.Forbidden
	}
	return q.AddDevice(ctx, db.AddDeviceParams{SubscriptionID: id, Fingerprint: fp})
}

type Adapter func([]db.VisibleNodesRow, string) any

// Feed 是 JSON 导出格式。credential 为空表示进程未配置凭证派生。
type Feed struct {
	Credential string               `json:"credential"`
	Nodes      []db.VisibleNodesRow `json:"nodes"`
	// Endpoints 供客户端配置导出使用，不进入 JSON 格式。
	Endpoints []db.VisibleEndpointsRow `json:"-"`
}

func adapter(format string) Adapter {
	switch format {
	case "json":
		return func(nodes []db.VisibleNodesRow, credential string) any {
			return Feed{Credential: credential, Nodes: nodes}
		}
	case "text":
		return func(nodes []db.VisibleNodesRow, _ string) any {
			lines := make([]string, 0, len(nodes))
			for _, n := range nodes {
				lines = append(lines, n.Endpoint)
			}
			return strings.Join(lines, "\n")
		}
	default:
		return nil
	}
}

func (s *Service) Download(ctx context.Context, key, device, format string) (any, error) {
	encode := adapter(format)
	if encode == nil || len(device) < 16 || len(device) > 128 || strings.IndexFunc(device, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, auth.Invalid
	}
	if len(key) != 43 {
		return nil, auth.Denied
	}
	feed, err := s.fetch(ctx, digest(key), device, format)
	if err != nil {
		return nil, err
	}
	return encode(feed.Nodes, feed.Credential), nil
}

// 普通拉取和客户端导入共用一致的授权、设备绑定和访问记录。
func (s *Service) fetch(ctx context.Context, keyDigest []byte, device, format string) (Feed, error) {
	var nodes []db.VisibleNodesRow
	var endpoints []db.VisibleEndpointsRow
	var credential string
	var denied bool
	err := s.tx(ctx, func(q *db.Queries) error {
		k, err := q.FindKey(ctx, keyDigest)
		if err != nil {
			return err
		}
		row, err := lock(ctx, q, k.UserID, k.SubscriptionID)
		if err != nil {
			return err
		}
		log := db.LogDownloadParams{KeyID: k.ID, Format: format}
		// 拒绝访问也要提交日志，事务结束后再返回统一错误。
		denied = true
		ok, err := q.CanDownload(ctx, k.ID)
		if err != nil {
			return err
		}
		if !ok {
			return q.LogDownload(ctx, log)
		}
		v, err := q.PlanTerms(ctx, row.VersionID)
		if err != nil {
			return err
		}
		now, err := q.DBTime(ctx)
		if err != nil {
			return err
		}
		if elapsed(row, now.Time) {
			return q.LogDownload(ctx, log)
		}
		p, err := period(ctx, q, row, v, now.Time)
		if err != nil {
			return err
		}
		if remaining(p.QuotaBytes, p.BonusBytes, p.UsedBytes) == 0 {
			return q.LogDownload(ctx, log)
		}
		nodes, err = q.VisibleNodes(ctx, v.ID)
		if err != nil {
			return err
		}
		if endpoints, err = q.VisibleEndpoints(ctx, v.ID); err != nil {
			return err
		}
		if format != "json" && format != "text" && len(supported(compatible(nodes, endpoints), format)) == 0 {
			return auth.Unavailable
		}
		log.DeviceID, err = bind(ctx, q, row.ID, device, v.DeviceLimit)
		if errors.Is(err, auth.Forbidden) {
			return q.LogDownload(ctx, log)
		}
		if err != nil {
			return err
		}
		if s.credential != nil {
			credential = s.credential(k.ID)
		}
		denied = false
		log.Success = true
		return q.LogDownload(ctx, log)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Feed{}, auth.Denied
	}
	if err != nil {
		return Feed{}, err
	}
	if denied {
		return Feed{}, auth.Denied
	}
	return Feed{Credential: credential, Nodes: nodes, Endpoints: endpoints}, nil
}
