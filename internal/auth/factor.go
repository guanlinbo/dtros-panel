package auth

import (
	"context"
	"crypto/subtle"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	db "dtros.panel/backend/database/generated"
)

func totpStep(secret, code string, now time.Time) (int64, error) {
	for _, offset := range []int{0, -1, 1} {
		t := now.Add(time.Duration(offset) * 30 * time.Second)
		ok, err := totp.ValidateCustom(code, secret, t, totp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err == nil && ok {
			return t.Unix() / 30, nil
		}
	}
	return 0, Denied
}

func (s *Service) adminFactor(ctx context.Context, q *db.Queries, admin db.Admin, code string) error {
	key, err := s.Keys.Open("admin/"+admin.Email, admin.TotpSecret)
	if err != nil {
		return err
	}
	step, err := totpStep(string(key), code, time.Now())
	if err != nil {
		return err
	}
	return one(q.AdminStep(ctx, db.AdminStepParams{ID: admin.ID, LastTotpStep: step}))
}

func (s *Service) checkFactors(ctx context.Context, q *db.Queries, id ID, code string) error {
	factors, err := q.Factors(ctx, id)
	if err != nil || len(factors) == 0 {
		return err
	}
	for _, f := range factors {
		if f.Kind == "recovery" {
			if subtle.ConstantTimeCompare(f.Material, digest(code)) == 1 {
				return one(q.UseRecovery(ctx, f.ID))
			}
			continue
		}
		key, err := s.Keys.Open("totp/"+id.String(), f.Material)
		if err != nil {
			return err
		}
		step, err := totpStep(string(key), code, time.Now())
		if err == nil {
			return one(q.UserStep(ctx, db.UserStepParams{ID: id, LastTotpStep: step}))
		}
	}
	return Denied
}

type Enrollment struct {
	Challenge string `json:"challenge"`
	URI       string `json:"uri"`
}

func (s *Service) BeginTOTP(ctx context.Context, a Actor) (Enrollment, error) {
	info, err := s.Profile(ctx, a)
	if err != nil {
		return Enrollment{}, err
	}
	if info.Totp {
		return Enrollment{}, Conflict
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "DTROS", AccountName: info.Email})
	if err != nil {
		return Enrollment{}, err
	}
	token, err := s.Challenge(ctx, a.ID, "totp", []byte(key.Secret()))
	return Enrollment{token, key.URL()}, err
}

func (s *Service) EnableTOTP(ctx context.Context, a Actor, token, password, code string) ([]string, error) {
	secret, err := s.Take(ctx, a.ID, "totp", token)
	if err != nil {
		return nil, err
	}
	step, err := totpStep(string(secret), code, time.Now())
	if err != nil {
		return nil, err
	}
	codes := make([]string, 10)
	err = s.tx(ctx, func(q *db.Queries) error {
		u, err := lockAccount(ctx, q, a)
		if err != nil {
			return err
		}
		if !s.matches(ctx, password, u.PasswordHash.String) {
			return Denied
		}
		encrypted, err := s.Keys.Seal("totp/"+a.ID.String(), secret)
		if err != nil {
			return err
		}
		if err = q.SetFactor(ctx, db.SetFactorParams{UserID: a.ID, Kind: "totp", Material: encrypted}); err != nil {
			return err
		}
		if err = one(q.UserStep(ctx, db.UserStepParams{ID: a.ID, LastTotpStep: step})); err != nil {
			return err
		}
		for i := range codes {
			codes[i] = randRecovery()
			if err = q.SetFactor(ctx, db.SetFactorParams{UserID: a.ID, Kind: "recovery", Material: digest(codes[i])}); err != nil {
				return err
			}
		}
		return q.EndUserSessions(ctx, a.ID)
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

func randRecovery() string { return randomToken()[:22] }

func (s *Service) DisableTOTP(ctx context.Context, a Actor, p Proof) error {
	return s.tx(ctx, func(q *db.Queries) error {
		if err := s.sensitive(ctx, q, a, p); err != nil {
			return err
		}
		if err := q.RemoveFactors(ctx, a.ID); err != nil {
			return err
		}
		return q.EndUserSessions(ctx, a.ID)
	})
}
