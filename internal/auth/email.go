package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
)

func (s *Service) SendCode(ctx context.Context, a Actor, email, purpose string) error {
	address, err := emailAddress(email)
	if err != nil {
		return err
	}
	if err = s.Limit(ctx, "mail", address, 1); err != nil {
		return err
	}
	var owner ID
	switch purpose {
	case "register", "change":
		if purpose == "change" {
			if !a.ID.Valid || a.Admin {
				return Forbidden
			}
			owner = a.ID
		}
	case "reset":
		u, err := s.q.FetchUser(ctx, address)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if u.Status != "active" {
			return nil
		}
		owner = u.ID
	default:
		return Invalid
	}
	if s.Mailer == nil {
		return Unavailable
	}
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%08d", n)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if owner.Valid {
			user, e := q.LockUser(ctx, owner)
			if e != nil {
				return e
			}
			if user.Status != "active" || (purpose == "reset" && user.Email != address) {
				return nil
			}
		}
		err := q.MailCode(ctx, db.MailCodeParams{Email: address, Purpose: purpose, Digest: s.Keys.MAC("mail/"+purpose+"/"+address, code), UserID: owner})
		if err != nil {
			return err
		}
		return s.Mailer.Enqueue(ctx, tx, address, purpose, code)
	})
}

// 错误尝试需要提交计数，正确验证码则与业务写入一同提交。
func (s *Service) withCode(ctx context.Context, owner ID, email, purpose, code string, apply func(*db.Queries) error) error {
	if len(code) != 8 {
		return Invalid
	}
	var valid bool
	err := s.tx(ctx, func(q *db.Queries) error {
		// 所有邮箱变更统一按账户、验证码、会话顺序加锁。
		if owner.Valid {
			if _, err := q.LockUser(ctx, owner); err != nil {
				return err
			}
		}
		var err error
		valid, err = q.AttemptCode(ctx, db.AttemptCodeParams{Email: email, Purpose: purpose, Candidate: s.Keys.MAC("mail/"+purpose+"/"+email, code), Owner: owner})
		if err != nil || !valid {
			return err
		}
		return apply(q)
	})
	if err != nil {
		return err
	}
	if !valid {
		return Denied
	}
	return nil
}

func (s *Service) Register(ctx context.Context, email, password, code, invite string) (string, error) {
	address, err := emailAddress(email)
	if err != nil || !validPassword(password) || (s.RequireInvite && invite == "") {
		return "", Invalid
	}
	status := "active"
	if s.Review {
		status = "pending"
	}
	err = s.withCode(ctx, ID{}, address, "register", code, func(q *db.Queries) error {
		hash, err := s.hash(ctx, password)
		if err != nil {
			return err
		}
		id, err := q.Register(ctx, db.RegisterParams{Email: address, PasswordHash: field(hash), Status: status})
		if err != nil {
			return err
		}
		if invite != "" {
			return one(q.RecordInvite(ctx, db.RecordInviteParams{InviteeID: id, Code: invite}))
		}
		return nil
	})
	return status, err
}

func (s *Service) Reset(ctx context.Context, email, password, code string) error {
	address, err := emailAddress(email)
	if err != nil || !validPassword(password) {
		return Invalid
	}
	u, err := s.q.FetchUser(ctx, address)
	if err != nil {
		return err
	}
	return s.withCode(ctx, u.ID, address, "reset", code, func(q *db.Queries) error {
		locked, err := q.LockUser(ctx, u.ID)
		if err != nil {
			return err
		}
		if locked.Email != address || locked.Status != "active" {
			return Denied
		}
		// 验证码发往该邮箱并已在本事务消费，等同于完成邮箱验证。管理员代建或改过邮箱的账户由此完成验证（决策 0016）。
		if err = q.MarkVerified(ctx, u.ID); err != nil {
			return err
		}
		return s.setPassword(ctx, q, u.ID, password)
	})
}

func (s *Service) setPassword(ctx context.Context, q *db.Queries, id ID, password string) error {
	hash, err := s.hash(ctx, password)
	if err != nil {
		return err
	}
	if err = q.ChangePassword(ctx, db.ChangePasswordParams{ID: id, PasswordHash: field(hash)}); err != nil {
		return err
	}
	if err = q.InvalidateCodes(ctx, id); err != nil {
		return err
	}
	return q.EndUserSessions(ctx, id)
}

type Proof struct {
	Password string `json:"password"`
	OTP      string `json:"otp"`
}

func (s *Service) sensitive(ctx context.Context, q *db.Queries, a Actor, p Proof) error {
	u, err := lockAccount(ctx, q, a)
	if err != nil {
		return err
	}
	if !s.matches(ctx, p.Password, u.PasswordHash.String) {
		return Denied
	}
	return s.checkFactors(ctx, q, a.ID, p.OTP)
}

func (s *Service) ChangeEmail(ctx context.Context, a Actor, p Proof, email, code string) error {
	address, err := emailAddress(email)
	if err != nil {
		return err
	}
	return s.withCode(ctx, a.ID, address, "change", code, func(q *db.Queries) error {
		if err := s.sensitive(ctx, q, a, p); err != nil {
			return err
		}
		if err := q.ChangeEmail(ctx, db.ChangeEmailParams{ID: a.ID, Email: address}); err != nil {
			return err
		}
		if err := q.InvalidateCodes(ctx, a.ID); err != nil {
			return err
		}
		return q.EndUserSessions(ctx, a.ID)
	})
}

func (s *Service) ChangePassword(ctx context.Context, a Actor, p Proof, password string) error {
	return s.tx(ctx, func(q *db.Queries) error {
		if err := s.sensitive(ctx, q, a, p); err != nil {
			return err
		}
		return s.setPassword(ctx, q, a.ID, password)
	})
}

func (s *Service) Close(ctx context.Context, a Actor, p Proof) error {
	return s.tx(ctx, func(q *db.Queries) error {
		if err := s.sensitive(ctx, q, a, p); err != nil {
			return err
		}
		if err := q.CloseAccount(ctx, a.ID); err != nil {
			return err
		}
		if err := q.InvalidateCodes(ctx, a.ID); err != nil {
			return err
		}
		return q.EndUserSessions(ctx, a.ID)
	})
}
