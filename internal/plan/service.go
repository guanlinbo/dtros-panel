package plan

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

type Service struct {
	q     *db.Queries
	admin *auth.Service
}

func New(pool *pgxpool.Pool, a *auth.Service) *Service { return &Service{db.New(pool), a} }

type Publish struct {
	PlanID      auth.ID   `json:"plan_id"`
	Expected    int64     `json:"expected_revision"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Period      string    `json:"period"`
	Count       int64     `json:"period_count"`
	Price       int64     `json:"price,string"`
	Currency    string    `json:"currency"`
	Quota       int64     `json:"quota_bytes,string"`
	Devices     int64     `json:"device_limit"`
	Rate        int64     `json:"rate_bps,string"`
	Renewable   bool      `json:"renewable"`
	Upgradable  bool      `json:"upgradable"`
	Reset       string    `json:"reset_rule"`
	Tier        int32     `json:"tier"`
	Groups      []auth.ID `json:"group_ids"`
	// ResetPrice 为用户手动重置当期流量的价格（套餐币种最小单位），为空表示不允许，"0" 表示免费。
	ResetPrice *string `json:"reset_price,omitempty"`
}

// resetPrice 解析可选的重置价格。
func (p Publish) resetPrice() (pgtype.Int8, bool) {
	if p.ResetPrice == nil {
		return pgtype.Int8{}, true
	}
	n, err := strconv.ParseInt(*p.ResetPrice, 10, 64)
	if err != nil || n < 0 || strconv.FormatInt(n, 10) != *p.ResetPrice {
		return pgtype.Int8{}, false
	}
	return pgtype.Int8{Int64: n, Valid: true}, true
}

func validName(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 160 && !strings.ContainsRune(s, 0)
}
func (p Publish) valid() bool {
	if !validName(p.Name) || len(p.Description) > 4096 || strings.ContainsRune(p.Description, 0) || len(p.Currency) != 3 || p.Tier < 0 || p.Price < 0 || p.Quota <= 0 || p.Rate < 0 || p.Devices < 1 || p.Devices > math.MaxInt32 || len(p.Groups) > 500 {
		return false
	}
	if p.Expected < 0 || p.Expected == math.MaxInt64 || p.PlanID.Valid != (p.Expected > 0) {
		return false
	}
	for _, r := range p.Currency {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	if p.Reset != "none" && p.Reset != "calendar_month" && p.Reset != "anniversary" {
		return false
	}
	seen := make(map[auth.ID]bool)
	for _, g := range p.Groups {
		if !g.Valid || seen[g] {
			return false
		}
		seen[g] = true
	}
	if (p.Period == "trial") != (p.Price == 0) {
		return false
	}
	switch p.Period {
	case "month":
		return p.Count > 0 && p.Count <= 120
	case "day":
		return p.Count > 0 && p.Count <= 3650
	case "trial":
		return p.Count > 0 && p.Count <= 3650 && !p.Renewable
	case "unlimited", "pack":
		return p.Count == 0 && !p.Renewable && p.Reset == "none" && (p.Period != "pack" || (!p.Upgradable && len(p.Groups) == 0))
	default:
		return false
	}
}

type Published struct {
	PlanID    auth.ID `json:"plan_id"`
	VersionID auth.ID `json:"version_id"`
	Revision  int64   `json:"revision"`
}

func (s *Service) Publish(ctx context.Context, a auth.Actor, proof auth.Approval, p Publish) (Published, error) {
	var out Published
	reset, ok := p.resetPrice()
	// 流量包与无限期套餐没有周期，不能重置。
	if !p.valid() || !ok || (reset.Valid && (p.Period == "pack" || p.Period == "unlimited")) {
		return out, auth.Invalid
	}
	err := s.admin.ManagePlans(ctx, a, proof, "plan.publish", func(q *db.Queries) (string, error) {
		id := p.PlanID
		if !id.Valid {
			var err error
			id, err = q.CreatePlan(ctx, p.Name)
			if err != nil {
				return "", err
			}
		} else {
			if _, err := q.LockPlan(ctx, id); err != nil {
				return "", missing(err)
			}
			rev, err := q.CurrentRevision(ctx, id)
			if err != nil {
				return "", err
			}
			if rev != p.Expected {
				return "", auth.Conflict
			}
			if err = q.RenamePlan(ctx, db.RenamePlanParams{ID: id, Name: p.Name}); err != nil {
				return "", err
			}
		}
		version, err := q.PublishPlan(ctx, db.PublishPlanParams{PlanID: id, Revision: p.Expected + 1, Description: p.Description, Period: p.Period, PeriodCount: p.Count, Price: p.Price, Currency: p.Currency, QuotaBytes: p.Quota, DeviceLimit: p.Devices, RateBps: p.Rate, Renewable: p.Renewable, Upgradable: p.Upgradable, ResetRule: p.Reset, Tier: p.Tier, ResetPrice: reset})
		if err != nil {
			return "", err
		}
		out = Published{id, version, p.Expected + 1}
		return version.String(), q.SetPlanGroups(ctx, db.SetPlanGroupsParams{VersionID: version, GroupIds: p.Groups})
	})
	return out, err
}
func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.NotFound
	}
	return err
}

type Settings struct {
	Public *bool  `json:"public"`
	Sort   *int32 `json:"sort_weight"`
	Stock  *int32 `json:"stock"`
}

func (s *Service) Configure(ctx context.Context, a auth.Actor, proof auth.Approval, id auth.ID, p Settings) error {
	if p.Public == nil || p.Sort == nil || p.Stock != nil && *p.Stock < 0 {
		return auth.Invalid
	}
	var stock pgtype.Int8
	if p.Stock != nil {
		stock = pgtype.Int8{Int64: int64(*p.Stock), Valid: true}
	}
	return s.admin.ManagePlans(ctx, a, proof, "plan.configure", func(q *db.Queries) (string, error) {
		if _, err := q.LockPlan(ctx, id); err != nil {
			return "", missing(err)
		}
		return id.String(), q.CatalogSettings(ctx, db.CatalogSettingsParams{ID: id, Public: *p.Public, SortWeight: int64(*p.Sort), Stock: stock})
	})
}

func (s *Service) Catalog(ctx context.Context, a auth.Actor, cursor auth.ID) ([]db.CatalogRow, error) {
	if a.Admin {
		if err := s.admin.CheckPlans(ctx, a); err != nil {
			return nil, err
		}
	}
	return s.q.Catalog(ctx, db.CatalogParams{IncludeHidden: a.Admin, CursorID: cursor})
}
func (s *Service) History(ctx context.Context, a auth.Actor, id, cursor auth.ID) ([]db.VersionsRow, error) {
	if err := s.admin.CheckPlans(ctx, a); err != nil {
		return nil, err
	}
	return s.q.Versions(ctx, db.VersionsParams{PlanID: id, CursorID: cursor})
}
func (s *Service) Groups(ctx context.Context, a auth.Actor, cursor auth.ID) ([]db.GroupsRow, error) {
	if err := s.admin.CheckPlans(ctx, a); err != nil {
		return nil, err
	}
	return s.q.Groups(ctx, cursor)
}
func (s *Service) AddGroup(ctx context.Context, a auth.Actor, proof auth.Approval, name string) (auth.ID, error) {
	var id auth.ID
	if !validName(name) {
		return id, auth.Invalid
	}
	err := s.admin.ManagePlans(ctx, a, proof, "group.create", func(q *db.Queries) (string, error) {
		var err error
		id, err = q.AddGroup(ctx, name)
		return id.String(), err
	})
	return id, err
}
