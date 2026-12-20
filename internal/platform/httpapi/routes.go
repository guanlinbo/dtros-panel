package httpapi

import (
	"context"
	"encoding/json"

	"github.com/go-chi/chi/v5"

	"dtros.panel/backend/internal/auth"
)

type registerCodeRequest struct {
	Email   string `json:"email"`
	Purpose string `json:"purpose"`
}

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Code     string `json:"code"`
	Invite   string `json:"invite"`
}

type resetPasswordRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	OTP      string `json:"otp"`
	Device   string `json:"device"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type renameRequest struct {
	DisplayName string `json:"display_name"`
}

type deviceNameRequest struct {
	Label string `json:"device_label"`
}

type revokeRequest struct {
	SessionID auth.ID `json:"session_id"`
}

type changePasswordRequest struct {
	Password    string `json:"password"`
	OTP         string `json:"otp"`
	NewPassword string `json:"new_password"`
}

type changeCodeRequest struct {
	Email string `json:"email"`
}

type changeEmailRequest struct {
	Email    string `json:"email"`
	Code     string `json:"code"`
	Password string `json:"password"`
	OTP      string `json:"otp"`
}

type closeAccountRequest struct {
	Password string `json:"password"`
	OTP      string `json:"otp"`
}

type enableTotpRequest struct {
	Password  string `json:"password"`
	OTP       string `json:"otp"`
	Challenge string `json:"challenge"`
}

type unlinkIdentityRequest struct {
	IdentityID auth.ID `json:"identity_id"`
	Password   string  `json:"password"`
	OTP        string  `json:"otp"`
}

type moderateRequest struct {
	Action string    `json:"action"`
	Ids    []auth.ID `json:"ids"`
	OTP    string    `json:"otp"`
}

type createRoleRequest struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	OTP         string   `json:"otp"`
}

type assignRoleRequest struct {
	AdminID auth.ID `json:"admin_id"`
	RoleID  auth.ID `json:"role_id"`
	Action  string  `json:"action"`
	OTP     string  `json:"otp"`
}

type googleLoginFinishRequest struct {
	Challenge string `json:"challenge"`
	State     string `json:"state"`
	Code      string `json:"code"`
	OTP       string `json:"otp"`
	Device    string `json:"device"`
}

type googleBindFinishRequest struct {
	Challenge string `json:"challenge"`
	State     string `json:"state"`
	Code      string `json:"code"`
	Password  string `json:"password"`
	OTP       string `json:"otp"`
}

type passkeyLoginFinishRequest struct {
	Challenge  string          `json:"challenge"`
	Credential json.RawMessage `json:"credential"`
	OTP        string          `json:"otp"`
	Device     string          `json:"device"`
}

type passkeyBindFinishRequest struct {
	Challenge  string          `json:"challenge"`
	Credential json.RawMessage `json:"credential"`
	Password   string          `json:"password"`
	OTP        string          `json:"otp"`
}

func (api IdentityAPI) Mount(r chi.Router) {
	ext := api.External
	s := ext.Auth
	r.Post("/api/v1/auth/code", endpoint(api, public, func(ctx context.Context, x call, b registerCodeRequest) (any, error) {
		if len(b.Email) == 0 || len(b.Purpose) == 0 || (b.Purpose != "register" && b.Purpose != "reset") {
			return nil, auth.Invalid
		}
		return nil, s.SendCode(ctx, x.actor, b.Email, b.Purpose)
	}))
	r.Post("/api/v1/auth/register", endpoint(api, public, func(ctx context.Context, x call, b registerRequest) (any, error) {
		if len(b.Email) == 0 || len(b.Password) == 0 || len(b.Code) == 0 {
			return nil, auth.Invalid
		}
		return s.Register(ctx, b.Email, b.Password, b.Code, b.Invite)
	}))
	r.Post("/api/v1/auth/reset", endpoint(api, public, func(ctx context.Context, x call, b resetPasswordRequest) (any, error) {
		if len(b.Email) == 0 || len(b.Password) == 0 || len(b.Code) == 0 {
			return nil, auth.Invalid
		}
		return nil, s.Reset(ctx, b.Email, b.Password, b.Code)
	}))
	r.Post("/api/v1/auth/login", endpoint(api, public, func(ctx context.Context, x call, b loginRequest) (any, error) {
		if len(b.Email) == 0 || len(b.Password) == 0 {
			return nil, auth.Invalid
		}
		x.client.Device = b.Device
		return s.Login(ctx, x.client, b.Email, auth.Proof{Password: b.Password, OTP: b.OTP}, false)
	}))
	r.Post("/api/v1/auth/refresh", endpoint(api, public, func(ctx context.Context, x call, b refreshRequest) (any, error) {
		b.RefreshToken = refreshValue(x.http, b.RefreshToken)
		if len(b.RefreshToken) == 0 {
			return nil, auth.Invalid
		}
		return s.Refresh(ctx, b.RefreshToken, false)
	}))
	r.Post("/api/v1/auth/logout", endpoint(api, user, func(ctx context.Context, x call, b empty) (any, error) {
		return nil, s.Logout(ctx, x.actor)
	}))
	r.Post("/api/v1/auth/logout-all", endpoint(api, user, func(ctx context.Context, x call, b empty) (any, error) {
		return nil, s.LogoutAll(ctx, x.actor)
	}))
	r.Get("/api/v1/user/profile", endpoint(api, user, func(ctx context.Context, x call, b empty) (any, error) {
		return s.Profile(ctx, x.actor)
	}))
	r.Patch("/api/v1/user/profile", endpoint(api, user, func(ctx context.Context, x call, b renameRequest) (any, error) {
		if len(b.DisplayName) == 0 {
			return nil, auth.Invalid
		}
		return nil, s.Rename(ctx, x.actor, b.DisplayName)
	}))
	r.Get("/api/v1/user/login-history", endpoint(api, user, func(ctx context.Context, x call, b empty) (any, error) {
		return s.History(ctx, x.actor, x.cursor)
	}))
	r.Get("/api/v1/devices", endpoint(api, user, func(ctx context.Context, x call, b empty) (any, error) {
		return s.Devices(ctx, x.actor, x.cursor)
	}))
	r.Patch("/api/v1/devices/{session}", endpoint(api, user, func(ctx context.Context, x call, b deviceNameRequest) (any, error) {
		id, err := pathID(x, "session")
		if err != nil {
			return nil, err
		}
		return nil, s.RenameSession(ctx, x.actor, id, b.Label)
	}))
	r.Post("/api/v1/devices/revoke", endpoint(api, user, func(ctx context.Context, x call, b revokeRequest) (any, error) {
		if !b.SessionID.Valid {
			return nil, auth.Invalid
		}
		return nil, s.Revoke(ctx, x.actor, b.SessionID)
	}))
	r.Post("/api/v1/user/password", endpoint(api, user, func(ctx context.Context, x call, b changePasswordRequest) (any, error) {
		if len(b.Password) == 0 || len(b.NewPassword) == 0 {
			return nil, auth.Invalid
		}
		return nil, s.ChangePassword(ctx, x.actor, auth.Proof{Password: b.Password, OTP: b.OTP}, b.NewPassword)
	}))
	r.Post("/api/v1/user/email/code", endpoint(api, user, func(ctx context.Context, x call, b changeCodeRequest) (any, error) {
		if len(b.Email) == 0 {
			return nil, auth.Invalid
		}
		return nil, s.SendCode(ctx, x.actor, b.Email, "change")
	}))
	r.Post("/api/v1/user/email", endpoint(api, user, func(ctx context.Context, x call, b changeEmailRequest) (any, error) {
		if len(b.Email) == 0 || len(b.Code) == 0 || len(b.Password) == 0 {
			return nil, auth.Invalid
		}
		return nil, s.ChangeEmail(ctx, x.actor, auth.Proof{Password: b.Password, OTP: b.OTP}, b.Email, b.Code)
	}))
	r.Post("/api/v1/user/close", endpoint(api, user, func(ctx context.Context, x call, b closeAccountRequest) (any, error) {
		if len(b.Password) == 0 {
			return nil, auth.Invalid
		}
		return nil, s.Close(ctx, x.actor, auth.Proof{Password: b.Password, OTP: b.OTP})
	}))
	r.Post("/api/v1/user/totp/begin", endpoint(api, user, func(ctx context.Context, x call, b empty) (any, error) {
		return s.BeginTOTP(ctx, x.actor)
	}))
	r.Post("/api/v1/user/totp/enable", endpoint(api, user, func(ctx context.Context, x call, b enableTotpRequest) (any, error) {
		if len(b.Password) == 0 || len(b.OTP) == 0 || len(b.Challenge) == 0 {
			return nil, auth.Invalid
		}
		return s.EnableTOTP(ctx, x.actor, b.Challenge, b.Password, b.OTP)
	}))
	r.Post("/api/v1/user/totp/disable", endpoint(api, user, func(ctx context.Context, x call, b closeAccountRequest) (any, error) {
		if len(b.Password) == 0 || len(b.OTP) == 0 {
			return nil, auth.Invalid
		}
		return nil, s.DisableTOTP(ctx, x.actor, auth.Proof{Password: b.Password, OTP: b.OTP})
	}))
	r.Get("/api/v1/user/identities", endpoint(api, user, func(ctx context.Context, x call, b empty) (any, error) {
		return s.Links(ctx, x.actor)
	}))
	r.Post("/api/v1/user/identities/unlink", endpoint(api, user, func(ctx context.Context, x call, b unlinkIdentityRequest) (any, error) {
		if !b.IdentityID.Valid || len(b.Password) == 0 {
			return nil, auth.Invalid
		}
		return nil, s.Unlink(ctx, x.actor, b.IdentityID, auth.Proof{Password: b.Password, OTP: b.OTP})
	}))
	r.Post("/api/v1/admin/auth/login", endpoint(api, public, func(ctx context.Context, x call, b loginRequest) (any, error) {
		if len(b.Email) == 0 || len(b.Password) == 0 || len(b.OTP) == 0 {
			return nil, auth.Invalid
		}
		x.client.Device = b.Device
		return s.Login(ctx, x.client, b.Email, auth.Proof{Password: b.Password, OTP: b.OTP}, true)
	}))
	r.Post("/api/v1/admin/auth/refresh", endpoint(api, public, func(ctx context.Context, x call, b refreshRequest) (any, error) {
		b.RefreshToken = refreshValue(x.http, b.RefreshToken)
		if len(b.RefreshToken) == 0 {
			return nil, auth.Invalid
		}
		return s.Refresh(ctx, b.RefreshToken, true)
	}))
	r.Post("/api/v1/admin/auth/logout", endpoint(api, administrator, func(ctx context.Context, x call, b empty) (any, error) {
		return nil, s.Logout(ctx, x.actor)
	}))
	r.Get("/api/v1/admin/users", endpoint(api, administrator, func(ctx context.Context, x call, b empty) (any, error) {
		return s.AdminUsers(ctx, x.actor, x.cursor, x.status)
	}))
	r.Post("/api/v1/admin/users/status", endpoint(api, administrator, func(ctx context.Context, x call, b moderateRequest) (any, error) {
		if len(b.Action) == 0 || len(b.Ids) == 0 || len(b.OTP) == 0 {
			return nil, auth.Invalid
		}
		return nil, s.ModerateUsers(ctx, x.actor, auth.Approval{OTP: b.OTP, Request: x.request}, b.Ids, b.Action)
	}))
	r.Get("/api/v1/admin/roles", endpoint(api, administrator, func(ctx context.Context, x call, b empty) (any, error) {
		return s.Roles(ctx, x.actor)
	}))
	r.Post("/api/v1/admin/roles", endpoint(api, administrator, func(ctx context.Context, x call, b createRoleRequest) (any, error) {
		if len(b.Name) == 0 || len(b.Permissions) == 0 || len(b.OTP) == 0 {
			return nil, auth.Invalid
		}
		return s.CreateRole(ctx, x.actor, auth.Approval{OTP: b.OTP, Request: x.request}, b.Name, b.Permissions)
	}))
	r.Post("/api/v1/admin/roles/assign", endpoint(api, administrator, func(ctx context.Context, x call, b assignRoleRequest) (any, error) {
		if !b.AdminID.Valid || !b.RoleID.Valid || len(b.Action) == 0 || len(b.OTP) == 0 || (b.Action != "grant" && b.Action != "revoke") {
			return nil, auth.Invalid
		}
		return nil, s.Assign(ctx, x.actor, auth.Approval{OTP: b.OTP, Request: x.request}, b.AdminID, b.RoleID, b.Action == "grant")
	}))
	r.Get("/api/v1/admin/audit", endpoint(api, administrator, func(ctx context.Context, x call, b empty) (any, error) {
		return s.Audit(ctx, x.actor, x.cursor)
	}))
	r.Post("/api/v1/auth/google/begin", endpoint(api, public, func(ctx context.Context, x call, b empty) (any, error) {
		return ext.BeginGoogle(ctx, x.actor)
	}))
	r.Post("/api/v1/auth/google/finish", endpoint(api, public, func(ctx context.Context, x call, b googleLoginFinishRequest) (any, error) {
		if len(b.Challenge) == 0 || len(b.State) == 0 || len(b.Code) == 0 {
			return nil, auth.Invalid
		}
		x.client.Device = b.Device
		return ext.FinishGoogle(ctx, x.actor, x.client, b.Challenge, b.State, b.Code, auth.Proof{OTP: b.OTP})
	}))
	r.Post("/api/v1/user/google/begin", endpoint(api, user, func(ctx context.Context, x call, b empty) (any, error) {
		return ext.BeginGoogle(ctx, x.actor)
	}))
	r.Post("/api/v1/user/google/finish", endpoint(api, user, func(ctx context.Context, x call, b googleBindFinishRequest) (any, error) {
		if len(b.Challenge) == 0 || len(b.State) == 0 || len(b.Code) == 0 || len(b.Password) == 0 {
			return nil, auth.Invalid
		}
		return ext.FinishGoogle(ctx, x.actor, x.client, b.Challenge, b.State, b.Code, auth.Proof{Password: b.Password, OTP: b.OTP})
	}))
	r.Post("/api/v1/auth/passkey/begin", endpoint(api, public, func(ctx context.Context, x call, b empty) (any, error) {
		return ext.BeginPasskey(ctx, x.actor)
	}))
	r.Post("/api/v1/auth/passkey/finish", endpoint(api, public, func(ctx context.Context, x call, b passkeyLoginFinishRequest) (any, error) {
		if len(b.Challenge) == 0 || len(b.Credential) == 0 {
			return nil, auth.Invalid
		}
		x.client.Device = b.Device
		return ext.FinishPasskey(ctx, x.actor, x.client, b.Challenge, b.Credential, auth.Proof{OTP: b.OTP})
	}))
	r.Post("/api/v1/user/passkey/begin", endpoint(api, user, func(ctx context.Context, x call, b empty) (any, error) {
		return ext.BeginPasskey(ctx, x.actor)
	}))
	r.Post("/api/v1/user/passkey/finish", endpoint(api, user, func(ctx context.Context, x call, b passkeyBindFinishRequest) (any, error) {
		if len(b.Challenge) == 0 || len(b.Credential) == 0 || len(b.Password) == 0 {
			return nil, auth.Invalid
		}
		return ext.FinishPasskey(ctx, x.actor, x.client, b.Challenge, b.Credential, auth.Proof{Password: b.Password, OTP: b.OTP})
	}))
}
