package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
)

// NewUser 为管理员代建用户的输入。代建用户没有密码，由本人用“找回密码”邮件验证码设置，管理员不接触用户口令。
type NewUser struct {
	Email       string `json:"email"`
	Status      string `json:"status"`
	DisplayName string `json:"display_name"`
}

// UserEdit 为管理员修改用户资料。修改邮箱会清除已验证标记、作废未使用的验证码并撤销该用户全部会话。
type UserEdit struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
}

func displayName(v string) (pgtype.Text, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return pgtype.Text{}, nil
	}
	if len(v) > 120 || strings.ContainsAny(v, "\r\n\x00") {
		return pgtype.Text{}, Invalid
	}
	return field(v), nil
}

// CreateUser 新建 active 或 pending 用户。邮箱重复由唯一约束返回冲突。
func (s *Service) CreateUser(ctx context.Context, a Actor, p Approval, in NewUser) (ID, error) {
	var id ID
	address, err := emailAddress(in.Email)
	if err != nil || (in.Status != "active" && in.Status != "pending") {
		return id, Invalid
	}
	name, err := displayName(in.DisplayName)
	if err != nil {
		return id, err
	}
	err = s.moderate(ctx, a, p, "users.manage", "user.create", func(q *db.Queries) (string, error) {
		var e error
		id, e = q.AdminCreateUser(ctx, db.AdminCreateUserParams{Email: address, Status: in.Status, DisplayName: name})
		return id.String(), e
	})
	return id, err
}

// EditUser 修改邮箱与显示名。已注销用户不可修改。
func (s *Service) EditUser(ctx context.Context, a Actor, p Approval, user ID, in UserEdit) error {
	address, err := emailAddress(in.Email)
	if err != nil || !user.Valid {
		return Invalid
	}
	name, err := displayName(in.DisplayName)
	if err != nil {
		return err
	}
	return s.moderate(ctx, a, p, "users.manage", "user.update", func(q *db.Queries) (string, error) {
		u, err := q.LockUser(ctx, user)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", NotFound
		}
		if err != nil {
			return "", err
		}
		if u.Status == "closed" {
			return "", Conflict
		}
		if err = q.AdminEditUser(ctx, db.AdminEditUserParams{ID: user, Email: address, DisplayName: name}); err != nil {
			return "", err
		}
		if u.Email != address {
			if err = q.InvalidateCodes(ctx, user); err != nil {
				return "", err
			}
			if err = q.RevokeUserSessions(ctx, user); err != nil {
				return "", err
			}
		}
		return user.String(), nil
	})
}
