package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/mail"
	"net/netip"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/platform/keys"
)

type Fault string

func (f Fault) Error() string { return string(f) }

const (
	NotFound    Fault = "not_found"
	Invalid     Fault = "invalid_request"
	Denied      Fault = "invalid_credentials"
	Forbidden   Fault = "forbidden"
	Limited     Fault = "rate_limited"
	Conflict    Fault = "conflict"
	Unavailable Fault = "unavailable"
)

type ID = pgtype.UUID
type Actor struct {
	ID, Session ID
	Admin       bool
}

type Client struct {
	IP     netip.Addr
	Device string
}

type Mailer interface {
	Enqueue(context.Context, pgx.Tx, string, string, string) error
}

type Options struct {
	Keys          *keys.Ring
	Mailer        Mailer
	Review        bool
	RequireInvite bool
}

type Service struct {
	Options
	pool  *pgxpool.Pool
	q     *db.Queries
	slots chan struct{}
}

func New(pool *pgxpool.Pool, opts Options) *Service {
	return &Service{Options: opts, pool: pool, q: db.New(pool), slots: make(chan struct{}, 2)}
}

func randomToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func digest(v string) []byte { d := sha256.Sum256([]byte(v)); return d[:] }

func emailAddress(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	a, err := mail.ParseAddress(v)
	if err != nil || a.Address != v || len(v) > 254 || strings.ContainsAny(v, "\r\n") {
		return "", Invalid
	}
	return v, nil
}

func field(v string) pgtype.Text { return pgtype.Text{String: v, Valid: true} }

func one(n int64, err error) error {
	if err != nil {
		return err
	}
	if n != 1 {
		return Denied
	}
	return nil
}

func (s *Service) tx(ctx context.Context, fn func(*db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(s.q.WithTx(tx)) })
}

func (s *Service) Limit(ctx context.Context, scope, key string, max int64) error {
	n, err := s.q.HitLimit(ctx, s.Keys.MAC("limit/"+scope, key))
	if err != nil {
		return err
	}
	if n > max {
		return Limited
	}
	return nil
}

func (s *Service) Authorize(ctx context.Context, token string, admin bool) (Actor, error) {
	a, err := s.parse(token, admin)
	if err != nil {
		return Actor{}, Denied
	}
	sess, err := s.q.LiveSession(ctx, a.Session)
	if err != nil {
		return Actor{}, err
	}
	if (admin && sess.AdminID != a.ID) || (!admin && sess.UserID != a.ID) {
		return Actor{}, Denied
	}
	return a, nil
}

func lockAccount(ctx context.Context, q *db.Queries, a Actor) (db.User, error) {
	if a.Admin {
		return db.User{}, Forbidden
	}
	u, err := q.LockUser(ctx, a.ID)
	if err != nil {
		return u, err
	}
	if u.Status != "active" {
		return u, Denied
	}
	session, err := q.LockSession(ctx, a.Session)
	if err != nil || session.UserID != a.ID {
		return u, Denied
	}
	return u, nil
}

func (s *Service) Logout(ctx context.Context, a Actor) error { return s.q.EndSession(ctx, a.Session) }

func (s *Service) LogoutAll(ctx context.Context, a Actor) error {
	return s.q.EndUserSessions(ctx, a.ID)
}

func (s *Service) Devices(ctx context.Context, a Actor, cursor ID) ([]db.DevicesRow, error) {
	return s.q.Devices(ctx, db.DevicesParams{UserID: a.ID, CursorID: cursor})
}

func DeviceLabel(raw string) (string, error) {
	label := strings.TrimSpace(raw)
	if label == "" || len(label) > 100 || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", Invalid
	}
	return label, nil
}

func (s *Service) RenameSession(ctx context.Context, a Actor, id ID, raw string) error {
	label, err := DeviceLabel(raw)
	if err != nil {
		return err
	}
	n, err := s.q.RenameSession(ctx, db.RenameSessionParams{ID: id, UserID: a.ID, DeviceLabel: label})
	if err == nil && n == 0 {
		return NotFound
	}
	return err
}

func (s *Service) Revoke(ctx context.Context, a Actor, id ID) error {
	return one(s.q.RevokeDevice(ctx, db.RevokeDeviceParams{ID: id, UserID: a.ID}))
}

func (s *Service) History(ctx context.Context, a Actor, cursor ID) ([]db.LoginHistoryRow, error) {
	return s.q.LoginHistory(ctx, db.LoginHistoryParams{UserID: a.ID, CursorID: cursor})
}

func (s *Service) Profile(ctx context.Context, a Actor) (db.ProfileRow, error) {
	return s.q.Profile(ctx, a.ID)
}

func (s *Service) Rename(ctx context.Context, a Actor, name string) error {
	name = strings.TrimSpace(name)
	if len(name) < 1 || len(name) > 120 {
		return Invalid
	}
	return s.q.RenameUser(ctx, db.RenameUserParams{ID: a.ID, DisplayName: field(name)})
}

func (s *Service) Challenge(ctx context.Context, owner ID, purpose string, payload []byte) (string, error) {
	token := randomToken()
	encoded, err := s.Keys.Seal("challenge/"+purpose+"/"+token, payload)
	if err != nil {
		return "", err
	}
	return token, s.q.PutChallenge(ctx, db.PutChallengeParams{Digest: digest(token), UserID: owner, Purpose: purpose, Payload: encoded})
}

func (s *Service) Take(ctx context.Context, owner ID, purpose, token string) ([]byte, error) {
	data, err := s.q.TakeChallenge(ctx, db.TakeChallengeParams{Digest: digest(token), Owner: owner, Purpose: purpose})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, Denied
	}
	if err != nil {
		return nil, err
	}
	return s.Keys.Open("challenge/"+purpose+"/"+token, data)
}
