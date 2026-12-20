package auth

import (
	"context"
	"time"

	"github.com/golang-jwt/jwt/v5"

	db "dtros.panel/backend/database/generated"
)

type Tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Session ID     `json:"session_id"`
	Expires int64  `json:"expires_at"`
}

func audience(admin bool) string {
	if admin {
		return "admin"
	}
	return "user"
}

func (s *Service) sign(a Actor, expiry time.Time) (string, error) {
	aud := audience(a.Admin)
	key, err := s.Keys.Derive(s.Keys.Current(), "jwt/"+aud)
	if err != nil {
		return "", err
	}
	t := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer: "dtros", Subject: a.ID.String(), ID: a.Session.String(), Audience: jwt.ClaimStrings{aud},
		IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(expiry)})
	t.Header["kid"] = s.Keys.Current()
	return t.SignedString(key)
}

func (s *Service) parse(raw string, admin bool) (Actor, error) {
	var a Actor
	aud := audience(admin)
	c := new(jwt.RegisteredClaims)
	t, err := jwt.ParseWithClaims(raw, c, func(t *jwt.Token) (any, error) {
		id, _ := t.Header["kid"].(string)
		return s.Keys.Derive(id, "jwt/"+aud)
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("dtros"), jwt.WithAudience(aud), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !t.Valid || a.ID.Scan(c.Subject) != nil || a.Session.Scan(c.ID) != nil {
		return Actor{}, Denied
	}
	a.Admin = admin
	return a, nil
}

func (s *Service) issue(ctx context.Context, q *db.Queries, sess db.Session, parent ID) (Tokens, error) {
	a := Actor{ID: sess.UserID, Session: sess.ID}
	if sess.AdminID.Valid {
		a.ID = sess.AdminID
		a.Admin = true
	}
	exp := time.Now().Add(10 * time.Minute)
	if exp.After(sess.ExpiresAt.Time) {
		exp = sess.ExpiresAt.Time
	}
	access, err := s.sign(a, exp)
	if err != nil {
		return Tokens{}, err
	}
	token := randomToken()
	err = q.StoreRefresh(ctx, db.StoreRefreshParams{SessionID: sess.ID, Digest: digest(token), ParentID: parent, ExpiresAt: sess.ExpiresAt})
	return Tokens{access, token, sess.ID, exp.Unix()}, err
}

func (s *Service) Refresh(ctx context.Context, raw string, admin bool) (Tokens, error) {
	var out Tokens
	hash := digest(raw)
	err := s.tx(ctx, func(q *db.Queries) error {
		id, err := q.FindRefresh(ctx, hash)
		if err != nil {
			return err
		}
		sess, err := q.LockSession(ctx, id)
		if err != nil {
			return err
		}
		if sess.AdminID.Valid != admin {
			return Denied
		}
		if _, err = q.LiveSession(ctx, id); err != nil {
			return err
		}
		state, err := q.RefreshState(ctx, hash)
		if err != nil {
			return err
		}
		// 重用必须提交撤销，不能因返回鉴权错误而回滚。
		if state.ConsumedAt.Valid {
			return q.EndSession(ctx, id)
		}
		if err = q.ConsumeRefresh(ctx, state.ID); err != nil {
			return err
		}
		out, err = s.issue(ctx, q, sess, state.ID)
		return err
	})
	if err != nil {
		return Tokens{}, err
	}
	if out.Access == "" {
		return Tokens{}, Denied
	}
	return out, nil
}
