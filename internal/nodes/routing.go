package nodes

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

type NewPolicy struct {
	Name   string `json:"name"`
	Scope  string `json:"scope"`
	Target ID     `json:"target_id"`
}

func (s *Service) AddPolicy(ctx context.Context, a auth.Actor, proof auth.Approval, p NewPolicy) (ID, error) {
	var id ID
	params := db.AddPolicyParams{Name: p.Name, Scope: p.Scope}
	switch p.Scope {
	case "global":
	case "group":
		params.GroupID = p.Target
	case "node":
		params.NodeID = p.Target
	case "plan":
		params.VersionID = p.Target
	case "subscription":
		params.SubscriptionID = p.Target
	default:
		return id, auth.Invalid
	}
	if !printable(p.Name, 80) || (p.Scope == "global") == p.Target.Valid {
		return id, auth.Invalid
	}
	err := s.admin.Manage(ctx, a, proof, "routing.manage", "routing.policy_create", func(q *db.Queries) (string, error) {
		var err error
		id, err = q.AddPolicy(ctx, params)
		return id.String(), err
	})
	return id, err
}

type Draft struct {
	DefaultAction string `json:"default_action"`
	Rules         []Rule `json:"rules"`
}

type DraftResult struct {
	VersionID ID    `json:"version_id"`
	Revision  int64 `json:"revision"`
}

// AddDraft 为策略新建未发布版本并写入规范化规则。发布前不会下发给节点。
func (s *Service) AddDraft(ctx context.Context, a auth.Actor, proof auth.Approval, policy ID, d Draft) (DraftResult, error) {
	var out DraftResult
	rules, err := Normalize(d.Rules)
	if err != nil || (d.DefaultAction != "allow" && d.DefaultAction != "deny") {
		return out, auth.Invalid
	}
	err = s.admin.Manage(ctx, a, proof, "routing.manage", "routing.draft", func(q *db.Queries) (string, error) {
		if _, err := q.LockPolicy(ctx, policy); err != nil {
			return "", missing(err)
		}
		rev, err := q.NextRoutingRevision(ctx, policy)
		if err != nil {
			return "", err
		}
		id, err := q.AddRoutingVersion(ctx, db.AddRoutingVersionParams{PolicyID: policy, Revision: rev, DefaultAction: d.DefaultAction, AdminID: a.ID})
		if err != nil {
			return "", err
		}
		for _, r := range rules {
			p := db.AddRoutingRuleParams{RoutingVersionID: id, Priority: r.Priority, Action: r.Action, Kind: r.Kind}
			switch r.Kind {
			case "domain", "suffix":
				p.Domain = pgtype.Text{String: r.Target, Valid: true}
			case "network":
				prefix := netip.MustParsePrefix(r.Target)
				p.Network = &prefix
			case "country":
				p.Country = pgtype.Text{String: r.Target, Valid: true}
			}
			if err = q.AddRoutingRule(ctx, p); err != nil {
				return "", err
			}
		}
		out = DraftResult{id, rev}
		return id.String(), nil
	})
	return out, err
}

func payload(ctx context.Context, q *db.Queries, p db.RoutingPolicy, v db.RoutingVersion) (Payload, error) {
	rows, err := q.VersionRules(ctx, v.ID)
	out := Payload{PolicyID: p.ID, Scope: p.Scope, Target: scopeTarget(p), VersionID: v.ID, Revision: v.Revision, DefaultAction: v.DefaultAction, Rules: make([]Canonical, 0, len(rows))}
	for _, r := range rows {
		out.Rules = append(out.Rules, Canonical{Priority: r.Priority, Action: r.Action, Kind: r.Kind, Target: r.Target})
	}
	return out, err
}

type Published struct {
	Revision int64  `json:"revision"`
	Digest   string `json:"digest"`
}

// Publish 冻结草稿、记录摘要并切换策略生效修订。回滚通过发布包含旧规则的新版本完成。
func (s *Service) Publish(ctx context.Context, a auth.Actor, proof auth.Approval, version ID) (Published, error) {
	var out Published
	err := s.admin.Manage(ctx, a, proof, "routing.manage", "routing.publish", func(q *db.Queries) (string, error) {
		v, err := q.LockRoutingVersion(ctx, version)
		if err != nil {
			return "", missing(err)
		}
		p, err := q.LockPolicy(ctx, v.PolicyID)
		if err != nil {
			return "", err
		}
		if v.PublishedAt.Valid || p.ActiveRevision.Valid && p.ActiveRevision.Int64 >= v.Revision {
			return "", auth.Conflict
		}
		body, err := payload(ctx, q, p, v)
		if err != nil {
			return "", err
		}
		_, sum, err := seal(body)
		if err != nil {
			return "", err
		}
		if err = q.PublishRouting(ctx, db.PublishRoutingParams{ID: v.ID, Digest: sum[:]}); err != nil {
			return "", err
		}
		if err = q.ActivateRouting(ctx, db.ActivateRoutingParams{ID: p.ID, ActiveRevision: pgtype.Int8{Int64: v.Revision, Valid: true}}); err != nil {
			return "", err
		}
		out = Published{v.Revision, hex.EncodeToString(sum[:])}
		return v.ID.String(), nil
	})
	return out, err
}

func (s *Service) Policies(ctx context.Context, a auth.Actor, cursor ID) ([]db.RoutingPolicy, error) {
	if err := s.admin.Check(ctx, a, "routing.manage"); err != nil {
		return nil, err
	}
	return s.q.Policies(ctx, cursor)
}

type VersionView struct {
	db.PolicyVersionsRow
	Digest string      `json:"digest"`
	Rules  []Canonical `json:"rules"`
}

func (s *Service) Versions(ctx context.Context, a auth.Actor, policy, cursor ID) ([]VersionView, error) {
	if err := s.admin.Check(ctx, a, "routing.manage"); err != nil {
		return nil, err
	}
	rows, err := s.q.PolicyVersions(ctx, db.PolicyVersionsParams{PolicyID: policy, CursorID: cursor})
	if err != nil {
		return nil, err
	}
	out := make([]VersionView, 0, len(rows))
	for _, r := range rows {
		rules, err := s.q.VersionRules(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		v := VersionView{r, hex.EncodeToString(r.Digest), make([]Canonical, 0, len(rules))}
		for _, x := range rules {
			v.Rules = append(v.Rules, Canonical{Priority: x.Priority, Action: x.Action, Kind: x.Kind, Target: x.Target})
		}
		out = append(out, v)
	}
	return out, nil
}

type Receipt struct {
	NodeID    ID                 `json:"node_id"`
	CreatedAt pgtype.Timestamptz `json:"created_at"`
	State     string             `json:"state"`
	Digest    string             `json:"digest"`
	ErrorCode string             `json:"error_code"`
}

func (s *Service) Receipts(ctx context.Context, a auth.Actor, version ID) ([]Receipt, error) {
	if err := s.admin.Check(ctx, a, "routing.manage"); err != nil {
		return nil, err
	}
	rows, err := s.q.VersionReceipts(ctx, version)
	out := make([]Receipt, 0, len(rows))
	for _, r := range rows {
		out = append(out, Receipt{r.NodeID, r.CreatedAt, r.State, hex.EncodeToString(r.Digest), r.ErrorCode.String})
	}
	return out, err
}

type Snapshot struct {
	Payload string `json:"payload"`
	Digest  string `json:"digest"`
}

// Routing 返回与节点相关的全部生效策略。载荷重算摘要与发布时不一致说明数据被破坏，拒绝下发。
func (s *Service) Routing(ctx context.Context, n db.Node) ([]Snapshot, error) {
	rows, err := s.q.NodeRouting(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Snapshot, 0, len(rows))
	for _, r := range rows {
		p := db.RoutingPolicy{ID: r.PolicyID, Scope: r.Scope, GroupID: r.GroupID, NodeID: r.NodeID, VersionID: r.PlanVersionID, SubscriptionID: r.SubscriptionID}
		v := db.RoutingVersion{ID: r.VersionID, Revision: r.Revision, DefaultAction: r.DefaultAction}
		body, err := payload(ctx, s.q, p, v)
		if err != nil {
			return nil, err
		}
		raw, sum, err := seal(body)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(sum[:], r.Digest) {
			return nil, errors.New("routing snapshot digest mismatch")
		}
		out = append(out, Snapshot{string(raw), hex.EncodeToString(sum[:])})
	}
	return out, nil
}

type NewReceipt struct {
	VersionID ID     `json:"version_id"`
	State     string `json:"state"`
	Digest    string `json:"digest"`
	ErrorCode string `json:"error_code"`
}

// Receipt 记录节点回执。applied 必须携带与发布一致的摘要，失败必须给出错误码。
func (s *Service) Receipt(ctx context.Context, n db.Node, r NewReceipt) error {
	v, err := s.q.PublishedVersion(ctx, r.VersionID)
	if err != nil {
		return missing(err)
	}
	params := db.AddReceiptParams{NodeID: n.ID, RoutingVersionID: v.ID, State: r.State}
	if r.Digest != "" {
		if params.Digest, err = hex.DecodeString(r.Digest); err != nil || len(params.Digest) != 32 || r.Digest != strings.ToLower(r.Digest) {
			return auth.Invalid
		}
	}
	switch r.State {
	case "applied":
		if r.ErrorCode != "" || !bytes.Equal(params.Digest, v.Digest) {
			return auth.Conflict
		}
	case "failed":
		if !printable(r.ErrorCode, 64) {
			return auth.Invalid
		}
		params.ErrorCode = pgtype.Text{String: r.ErrorCode, Valid: true}
	case "removed":
		if r.ErrorCode != "" {
			return auth.Invalid
		}
	default:
		return auth.Invalid
	}
	return s.q.AddReceipt(ctx, params)
}
