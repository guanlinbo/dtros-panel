package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

type ID = auth.ID
type Service struct {
	q      *db.Queries
	admin  *auth.Service
	google bool
}

func New(pool *pgxpool.Pool, admin *auth.Service, google bool) *Service {
	return &Service{db.New(pool), admin, google}
}

type Article struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Body     string `json:"body"`
}
type Download struct {
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Version  string `json:"version"`
	URL      string `json:"url"`
}
type Content struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Contact     string     `json:"contact"`
	Articles    []Article  `json:"articles"`
	Downloads   []Download `json:"downloads"`
	Terms       string     `json:"terms"`
	Privacy     string     `json:"privacy"`
	Refund      string     `json:"refund"`
}
type Site struct {
	Content
	Revision int64 `json:"revision"`
	Google   bool  `json:"google_enabled"`
}

func (s *Service) Read(ctx context.Context) (Site, error) {
	out := Site{Content: Content{Name: "DTROS", Articles: []Article{}, Downloads: []Download{}}, Google: s.google}
	r, err := s.q.PublicContent(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Revision = r.Revision
	err = json.Unmarshal(r.Value, &out.Content)
	return out, err
}
func (c Content) valid() bool {
	if strings.TrimSpace(c.Name) == "" || len(c.Name) > 100 || len(c.Contact) > 256 || len(c.Description) > 1000 || c.Articles == nil || c.Downloads == nil {
		return false
	}
	seen := map[string]bool{}
	for _, a := range c.Articles {
		if a.ID == "" || seen[a.ID] || strings.TrimSpace(a.Title) == "" || strings.TrimSpace(a.Body) == "" || strings.ContainsAny(a.ID, "?#/%\\ ") || a.ID == "." || a.ID == ".." {
			return false
		}
		seen[a.ID] = true
	}
	for _, d := range c.Downloads {
		u, err := url.Parse(d.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.Platform) == "" {
			return false
		}
	}
	return true
}
func (s *Service) Save(ctx context.Context, a auth.Actor, proof auth.Approval, rev int64, c Content) error {
	if rev < 0 || !c.valid() {
		return auth.Invalid
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.admin.Manage(ctx, a, proof, "content.manage", "site.update", func(q *db.Queries) (string, error) {
		n, e := q.SetPublicContent(ctx, db.SetPublicContentParams{Content: data, Expected: rev})
		if e == nil && n != 1 {
			return "", auth.Conflict
		}
		return "site.public", e
	})
}
func (s *Service) Me(ctx context.Context, a auth.Actor) (db.AdminInfoRow, error) {
	if !a.Admin {
		return db.AdminInfoRow{}, auth.Forbidden
	}
	return s.q.AdminInfo(ctx, a.ID)
}
func (s *Service) Staff(ctx context.Context, a auth.Actor, cursor ID) ([]db.ListStaffRow, error) {
	if err := s.admin.Check(ctx, a, "roles.manage"); err != nil {
		return nil, err
	}
	return s.q.ListStaff(ctx, cursor)
}
func (s *Service) Orders(ctx context.Context, a auth.Actor, cursor ID, state string) ([]db.ListOrdersRow, error) {
	if err := s.admin.Check(ctx, a, "billing.manage"); err != nil {
		return nil, err
	}
	return s.q.ListOrders(ctx, db.ListOrdersParams{CursorID: cursor, Status: state})
}
func (s *Service) Subscriptions(ctx context.Context, a auth.Actor, cursor ID, state string) ([]db.ListEntitlementsRow, error) {
	if err := s.admin.Check(ctx, a, "users.read"); err != nil {
		return nil, err
	}
	return s.q.ListEntitlements(ctx, db.ListEntitlementsParams{CursorID: cursor, Status: state})
}
func (s *Service) Nodes(ctx context.Context, user, id ID) ([]db.SubscriptionNodesRow, error) {
	_, err := s.q.Owned(ctx, db.OwnedParams{ID: id, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.NotFound
	}
	if err != nil {
		return nil, err
	}
	return s.q.SubscriptionNodes(ctx, db.SubscriptionNodesParams{ID: id, UserID: user})
}

type Summary struct {
	db.OrderSummaryRow
	RefundTickets []db.RefundTicketsRow `json:"refund_tickets"`
}

func (s *Service) Summary(ctx context.Context, user, id ID) (Summary, error) {
	r, err := s.q.OrderSummary(ctx, db.OrderSummaryParams{ID: id, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return Summary{}, auth.NotFound
	}
	if err != nil {
		return Summary{}, err
	}
	tickets, err := s.q.RefundTickets(ctx, db.RefundTicketsParams{RefundOrderID: id, UserID: user})
	return Summary{r, tickets}, err
}
