package auth

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
)

func (s *Service) Login(ctx context.Context, client Client, email string, p Proof, admin bool) (Tokens, error) {
	address, err := emailAddress(email)
	if err != nil || len(p.Password) > 256 {
		return Tokens{}, Invalid
	}
	if err = s.Limit(ctx, "login/"+audience(admin), address, 8); err != nil {
		return Tokens{}, err
	}
	var id ID
	var hash string
	if admin {
		var account db.Admin
		account, err = s.q.AdminByEmail(ctx, address)
		id, hash = account.ID, account.PasswordHash
	} else {
		var u db.User
		u, err = s.q.FetchUser(ctx, address)
		id, hash = u.ID, u.PasswordHash.String
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Tokens{}, err
	}
	correct := s.matches(ctx, p.Password, hash)
	return s.login(ctx, client, id, admin, func(q *db.Queries) error {
		if !correct {
			return Denied
		}
		if admin {
			account, err := q.LockAdmin(ctx, id)
			if err != nil {
				return err
			}
			if hash != account.PasswordHash {
				return Denied
			}
			return s.adminFactor(ctx, q, account, p.OTP)
		}
		u, err := q.LockUser(ctx, id)
		if err != nil {
			return err
		}
		if u.Status != "active" || hash != u.PasswordHash.String || u.Email != address {
			return Denied
		}
		return s.checkFactors(ctx, q, id, p.OTP)
	})
}

func (s *Service) login(ctx context.Context, c Client, id ID, admin bool, verify func(*db.Queries) error) (Tokens, error) {
	if len(c.Device) > 100 || !c.IP.IsValid() {
		return Tokens{}, Invalid
	}
	event := db.LogLoginParams{Source: c.IP}
	if admin {
		event.AdminID = id
	} else {
		event.UserID = id
	}
	var out Tokens
	err := s.tx(ctx, func(q *db.Queries) error {
		if err := verify(q); err != nil {
			return err
		}
		session, err := q.StartSession(ctx, db.StartSessionParams{AdminID: event.AdminID, UserID: event.UserID, DeviceLabel: c.Device})
		if err != nil {
			return err
		}
		out, err = s.issue(ctx, q, session, ID{})
		if err != nil {
			return err
		}
		event.Success = true
		return q.LogLogin(ctx, event)
	})
	if err != nil {
		if errors.Is(err, Denied) || errors.Is(err, pgx.ErrNoRows) {
			event.Success = false
			if e := s.q.LogLogin(ctx, event); e != nil {
				return Tokens{}, e
			}
			return Tokens{}, Denied
		}
		return Tokens{}, err
	}
	return out, nil
}
