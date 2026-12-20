package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/oauth2"

	db "dtros.panel/backend/database/generated"
)

type GoogleProvider interface {
	URL(state, nonce, verifier string) string
	Subject(ctx context.Context, code, nonce, verifier string) (string, error)
}

type External struct {
	Auth     *Service
	Google   GoogleProvider
	Passkeys *webauthn.WebAuthn
}

type IdentityInfo struct {
	ID       ID     `json:"id"`
	Provider string `json:"provider"`
}

func (s *Service) Links(ctx context.Context, a Actor) ([]IdentityInfo, error) {
	list, err := s.q.Identities(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	out := make([]IdentityInfo, 0, len(list))
	for _, i := range list {
		out = append(out, IdentityInfo{i.ID, i.Provider})
	}
	return out, nil
}

func (s *Service) Unlink(ctx context.Context, a Actor, id ID, p Proof) error {
	return s.tx(ctx, func(q *db.Queries) error {
		if err := s.sensitive(ctx, q, a, p); err != nil {
			return err
		}
		if err := one(q.Unbind(ctx, db.UnbindParams{ID: id, UserID: a.ID})); err != nil {
			return err
		}
		return q.EndUserSessions(ctx, a.ID)
	})
}

func (s *Service) bind(ctx context.Context, a Actor, p Proof, provider, key string, value []byte) error {
	return s.tx(ctx, func(q *db.Queries) error {
		if err := s.sensitive(ctx, q, a, p); err != nil {
			return err
		}
		return q.BindIdentity(ctx, db.BindIdentityParams{UserID: a.ID, Provider: provider, Subject: key, PublicKey: value})
	})
}

func (s *Service) externalLogin(ctx context.Context, c Client, link db.Identity, otp string, credential *webauthn.Credential) (Tokens, error) {
	if err := s.Limit(ctx, "login/user", link.UserID.String(), 8); err != nil {
		return Tokens{}, err
	}
	return s.login(ctx, c, link.UserID, false, func(q *db.Queries) error {
		user, err := q.LockUser(ctx, link.UserID)
		if err != nil {
			return err
		}
		if user.Status != "active" {
			return Denied
		}
		current, err := q.Identity(ctx, db.IdentityParams{Provider: link.Provider, Subject: link.Subject})
		if err != nil || current.ID != link.ID {
			return Denied
		}
		if credential != nil {
			raw, err := json.Marshal(credential)
			if err != nil {
				return err
			}
			if err = one(q.UpdateCredential(ctx, db.UpdateCredentialParams{ID: link.ID, PublicKey: raw, SignCount: int64(credential.Authenticator.SignCount), Previous: link.PublicKey})); err != nil {
				return err
			}
		}
		return s.checkFactors(ctx, q, user.ID, otp)
	})
}

type GoogleBegin struct {
	Challenge string `json:"challenge"`
	URL       string `json:"url"`
}

type googleState struct{ State, Nonce, Verifier string }

func (e External) BeginGoogle(ctx context.Context, a Actor) (GoogleBegin, error) {
	if e.Google == nil {
		return GoogleBegin{}, Unavailable
	}
	data := googleState{randomToken(), randomToken(), oauth2.GenerateVerifier()}
	raw, err := json.Marshal(data)
	if err != nil {
		return GoogleBegin{}, err
	}
	handle, err := e.Auth.Challenge(ctx, a.ID, "google", raw)
	return GoogleBegin{handle, e.Google.URL(data.State, data.Nonce, data.Verifier)}, err
}

func (e External) FinishGoogle(ctx context.Context, a Actor, c Client, handle, state, code string, p Proof) (any, error) {
	if e.Google == nil {
		return nil, Unavailable
	}
	raw, err := e.Auth.Take(ctx, a.ID, "google", handle)
	if err != nil {
		return nil, err
	}
	var data googleState
	if json.Unmarshal(raw, &data) != nil || data.State != state {
		return nil, Denied
	}
	subject, err := e.Google.Subject(ctx, code, data.Nonce, data.Verifier)
	if err != nil {
		return nil, Denied
	}
	if a.ID.Valid {
		return nil, e.Auth.bind(ctx, a, p, "google", subject, nil)
	}
	link, err := e.Auth.q.Identity(ctx, db.IdentityParams{Provider: "google", Subject: subject})
	if err != nil {
		return nil, err
	}
	return e.Auth.externalLogin(ctx, c, link, p.OTP, nil)
}

type passkeyUser struct {
	id          ID
	email       string
	credentials []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte { return u.id.Bytes[:] }

func (u passkeyUser) WebAuthnName() string { return u.email }

func (u passkeyUser) WebAuthnDisplayName() string { return u.email }

func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func (e External) user(ctx context.Context, id ID) (passkeyUser, error) {
	profile, err := e.Auth.q.Profile(ctx, id)
	if err != nil {
		return passkeyUser{}, err
	}
	u := passkeyUser{id: id, email: profile.Email}
	links, err := e.Auth.q.Identities(ctx, id)
	if err != nil {
		return u, err
	}
	for _, link := range links {
		if link.Provider != "passkey" {
			continue
		}
		var cred webauthn.Credential
		if err = json.Unmarshal(link.PublicKey, &cred); err != nil {
			return u, err
		}
		u.credentials = append(u.credentials, cred)
	}
	return u, nil
}

type PasskeyBegin struct {
	Challenge string `json:"challenge"`
	Options   any    `json:"options"`
}

func (e External) BeginPasskey(ctx context.Context, a Actor) (PasskeyBegin, error) {
	if e.Passkeys == nil {
		return PasskeyBegin{}, Unavailable
	}
	var data *webauthn.SessionData
	var out PasskeyBegin
	var err error
	if a.ID.Valid {
		u, loadErr := e.user(ctx, a.ID)
		if loadErr != nil {
			return out, loadErr
		}
		out.Options, data, err = e.Passkeys.BeginRegistration(u, webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired))
	} else {
		out.Options, data, err = e.Passkeys.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	}
	if err != nil {
		return out, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return out, err
	}
	out.Challenge, err = e.Auth.Challenge(ctx, a.ID, "passkey", raw)
	return out, err
}

func (e External) FinishPasskey(ctx context.Context, a Actor, c Client, token string, response json.RawMessage, p Proof) (any, error) {
	if e.Passkeys == nil {
		return nil, Unavailable
	}
	raw, err := e.Auth.Take(ctx, a.ID, "passkey", token)
	if err != nil {
		return nil, err
	}
	var data webauthn.SessionData
	if json.Unmarshal(raw, &data) != nil || (!data.Expires.IsZero() && !data.Expires.After(time.Now())) {
		return nil, Denied
	}
	if a.ID.Valid {
		u, err := e.user(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
		if err != nil {
			return nil, Invalid
		}
		credential, err := e.Passkeys.CreateCredential(u, data, parsed)
		if err != nil {
			return nil, Denied
		}
		value, err := json.Marshal(credential)
		if err != nil {
			return nil, err
		}
		return nil, e.Auth.bind(ctx, a, p, "passkey", base64.RawURLEncoding.EncodeToString(credential.ID), value)
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return nil, Invalid
	}
	var link db.Identity
	_, cred, err := e.Passkeys.ValidatePasskeyLogin(func(rawID, handle []byte) (webauthn.User, error) {
		var loadErr error
		link, loadErr = e.Auth.q.Identity(ctx, db.IdentityParams{Provider: "passkey", Subject: base64.RawURLEncoding.EncodeToString(rawID)})
		if loadErr != nil || string(handle) != string(link.UserID.Bytes[:]) {
			return nil, Denied
		}
		return e.user(ctx, link.UserID)
	}, data, parsed)
	if err != nil || cred.Authenticator.CloneWarning {
		return nil, Denied
	}
	return e.Auth.externalLogin(ctx, c, link, p.OTP, cred)
}
