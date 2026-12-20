package promotion

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

// 佣金提现开关保存在 settings 表，缺省为关闭，即佣金只能转入钱包消费。
const withdrawalKey = "commission.withdrawal"

type Settings struct {
	Withdrawal bool `json:"withdrawal"`
}

func withdrawable(ctx context.Context, q *db.Queries) (bool, error) {
	raw, err := q.GetSetting(ctx, withdrawalKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var on bool
	if err = json.Unmarshal(raw, &on); err != nil {
		return false, err
	}
	return on, nil
}

func (s *Service) Settings(ctx context.Context, a auth.Actor) (Settings, error) {
	if err := s.admin.Check(ctx, a, "affiliate.manage"); err != nil {
		return Settings{}, err
	}
	on, err := withdrawable(ctx, s.q)
	return Settings{on}, err
}

// SetWithdrawal 开关佣金提现。关闭只阻止新申请，已提交的提现仍可审核完结。
func (s *Service) SetWithdrawal(ctx context.Context, a auth.Actor, proof auth.Approval, on bool) error {
	action := "settings.withdrawal_off"
	if on {
		action = "settings.withdrawal_on"
	}
	raw, _ := json.Marshal(on)
	return s.admin.Manage(ctx, a, proof, "affiliate.manage", action, func(q *db.Queries) (string, error) {
		return withdrawalKey, q.PutSetting(ctx, db.PutSettingParams{Key: withdrawalKey, Value: raw})
	})
}
