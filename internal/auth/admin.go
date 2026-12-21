package auth

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	db "dtros.panel/backend/database/generated"
)

func permissions() []string {
	return []string{"users.read", "users.manage", "roles.manage", "audit.read", "plans.manage", "billing.manage", "nodes.manage", "routing.manage", "affiliate.manage", "support.manage", "content.manage", "reports.read", "finance.adjust", "redeem.manage"}
}

func addRole(ctx context.Context, q *db.Queries, name string, codes []string) (ID, error) {
	if strings.TrimSpace(name) == "" || len(name) > 80 || len(codes) == 0 {
		return ID{}, Invalid
	}
	id, err := q.NewRole(ctx, name)
	if err != nil {
		return ID{}, err
	}
	valid := map[string]bool{}
	for _, code := range permissions() {
		valid[code] = true
	}
	for _, code := range codes {
		if !valid[code] {
			return ID{}, Invalid
		}
		delete(valid, code)
		if err = q.GrantPermission(ctx, db.GrantPermissionParams{Code: code, RoleID: id}); err != nil {
			return ID{}, err
		}
	}
	return id, nil
}

type Provision struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Secret   string `json:"totp_secret"`
	OTP      string `json:"otp"`
	Role     ID     `json:"role_id"`
}

func (s *Service) ProvisionAdmin(ctx context.Context, in Provision) (ID, error) {
	email, err := emailAddress(in.Email)
	if err != nil || len(in.Secret) < 32 {
		return ID{}, Invalid
	}
	step, err := totpStep(in.Secret, in.OTP, time.Now())
	if err != nil {
		return ID{}, err
	}
	hash, err := s.hash(ctx, in.Password)
	if err != nil {
		return ID{}, err
	}
	cipher, err := s.Keys.Seal("admin/"+email, []byte(in.Secret))
	if err != nil {
		return ID{}, err
	}
	var id ID
	err = s.tx(ctx, func(q *db.Queries) error {
		var e error
		id, e = q.NewAdmin(ctx, db.NewAdminParams{Email: email, PasswordHash: hash, TotpSecret: cipher})
		if e != nil {
			return e
		}
		if e = one(q.AdminStep(ctx, db.AdminStepParams{ID: id, LastTotpStep: step})); e != nil {
			return e
		}
		role := in.Role
		if !role.Valid {
			role, e = addRole(ctx, q, "owner", permissions())
			if e != nil {
				return e
			}
		}
		if e = q.GrantRole(ctx, db.GrantRoleParams{AdminID: id, RoleID: role}); e != nil {
			return e
		}
		return q.Audit(ctx, db.AuditParams{Action: "admin.provision", Target: id.String(), RequestID: randomToken(), Details: []byte(`{"source":"cli","role_id":"` + role.String() + `"}`)})
	})
	return id, err
}

func allowed(ctx context.Context, q *db.Queries, a Actor, code string) error {
	if !a.Admin {
		return Forbidden
	}
	ok, err := q.Allowed(ctx, db.AllowedParams{AdminID: a.ID, Code: code})
	if err != nil {
		return err
	}
	if !ok {
		return Forbidden
	}
	return nil
}

func (s *Service) AdminUsers(ctx context.Context, a Actor, cursor ID, status string) ([]db.UserPageRow, error) {
	if err := allowed(ctx, s.q, a, "users.read"); err != nil {
		return nil, err
	}
	return s.q.UserPage(ctx, db.UserPageParams{CursorID: cursor, FilterStatus: status})
}

func (s *Service) Roles(ctx context.Context, a Actor) ([]db.AdminRolesRow, error) {
	if err := allowed(ctx, s.q, a, "roles.manage"); err != nil {
		return nil, err
	}
	return s.q.AdminRoles(ctx)
}

func (s *Service) Audit(ctx context.Context, a Actor, cursor ID) ([]db.AuditEvent, error) {
	if err := allowed(ctx, s.q, a, "audit.read"); err != nil {
		return nil, err
	}
	return s.q.AuditPage(ctx, cursor)
}

type Approval struct{ OTP, Request string }

func (s *Service) moderate(ctx context.Context, a Actor, proof Approval, permission, action string, apply func(*db.Queries) (string, error)) error {
	if !a.Admin {
		return Forbidden
	}
	return s.tx(ctx, func(q *db.Queries) error {
		admin, err := q.LockAdmin(ctx, a.ID)
		if err != nil {
			return err
		}
		sess, err := q.LockSession(ctx, a.Session)
		if err != nil || sess.AdminID != a.ID {
			return Denied
		}
		if err = allowed(ctx, q, a, permission); err != nil {
			return err
		}
		if err = s.adminFactor(ctx, q, admin, proof.OTP); err != nil {
			return err
		}
		target, err := apply(q)
		if err != nil {
			return err
		}
		return q.Audit(ctx, db.AuditParams{AdminID: a.ID, Action: action, Target: target, RequestID: proof.Request, Details: []byte("{}")})
	})
}

func (s *Service) ModerateUsers(ctx context.Context, a Actor, p Approval, ids []ID, action string) error {
	if len(ids) == 0 || len(ids) > 100 {
		return Invalid
	}
	var from, to string
	switch action {
	case "approve":
		from, to = "pending", "active"
	case "ban":
		from, to = "active", "banned"
	case "unban":
		from, to = "banned", "active"
	default:
		return Invalid
	}
	return s.moderate(ctx, a, p, "users.manage", "users."+action, func(q *db.Queries) (string, error) {
		n, err := q.BulkStatus(ctx, db.BulkStatusParams{NewStatus: to, OldStatus: from, Ids: ids})
		if err != nil {
			return "", err
		}
		if int(n) != len(ids) {
			return "", Conflict
		}
		if action == "ban" {
			if err = q.BulkRevoke(ctx, ids); err != nil {
				return "", err
			}
		}
		raw, err := json.Marshal(ids)
		return string(raw), err
	})
}

func (s *Service) CreateRole(ctx context.Context, a Actor, p Approval, name string, codes []string) (ID, error) {
	var id ID
	err := s.moderate(ctx, a, p, "roles.manage", "role.create", func(q *db.Queries) (string, error) {
		var e error
		id, e = addRole(ctx, q, name, codes)
		return id.String(), e
	})
	return id, err
}

func (s *Service) Assign(ctx context.Context, a Actor, p Approval, admin, role ID, grant bool) error {
	if !admin.Valid || !role.Valid || admin == a.ID {
		return Invalid
	}
	action := "role.revoke"
	if grant {
		action = "role.grant"
	}
	return s.moderate(ctx, a, p, "roles.manage", action, func(q *db.Queries) (string, error) {
		target := admin.String() + "/" + role.String()
		if grant {
			return target, q.GrantRole(ctx, db.GrantRoleParams{AdminID: admin, RoleID: role})
		}
		return target, q.RevokeRole(ctx, db.RevokeRoleParams{AdminID: admin, RoleID: role})
	})
}

func (s *Service) CheckPlans(ctx context.Context, a Actor) error {
	return allowed(ctx, s.q, a, "plans.manage")
}

func (s *Service) ManagePlans(ctx context.Context, a Actor, p Approval, action string, apply func(*db.Queries) (string, error)) error {
	return s.moderate(ctx, a, p, "plans.manage", action, apply)
}

func (s *Service) CheckBilling(ctx context.Context, a Actor) error {
	return allowed(ctx, s.q, a, "billing.manage")
}

func (s *Service) ManageBilling(ctx context.Context, a Actor, p Approval, action string, apply func(*db.Queries) (string, error)) error {
	return s.moderate(ctx, a, p, "billing.manage", action, apply)
}

// Check 校验管理员拥有指定权限，供业务服务的只读管理操作使用。
func (s *Service) Check(ctx context.Context, a Actor, permission string) error {
	return allowed(ctx, s.q, a, permission)
}

// Manage 在同一事务内校验权限、会话与动态码，执行写操作并写入审计。
func (s *Service) Manage(ctx context.Context, a Actor, p Approval, permission, action string, apply func(*db.Queries) (string, error)) error {
	return s.moderate(ctx, a, p, permission, action, apply)
}

// Act 用于高频且影响单个对象的管理操作，例如工单回复：同一事务内锁管理员、核对会话与权限并写审计，但不要求动态码。
func (s *Service) Act(ctx context.Context, a Actor, request, permission, action string, apply func(*db.Queries) (string, error)) error {
	if !a.Admin {
		return Forbidden
	}
	return s.tx(ctx, func(q *db.Queries) error {
		if _, err := q.LockAdmin(ctx, a.ID); err != nil {
			return err
		}
		sess, err := q.LockSession(ctx, a.Session)
		if err != nil || sess.AdminID != a.ID {
			return Denied
		}
		if err = allowed(ctx, q, a, permission); err != nil {
			return err
		}
		target, err := apply(q)
		if err != nil {
			return err
		}
		return q.Audit(ctx, db.AuditParams{AdminID: a.ID, Action: action, Target: target, RequestID: request, Details: []byte("{}")})
	})
}
