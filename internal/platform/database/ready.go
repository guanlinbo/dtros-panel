package database

import (
	"context"
	"errors"

	"dtros.panel/backend/database/generated"
)

func Ready(db generated.DBTX) func(context.Context) error {
	q := generated.New(db)
	return func(ctx context.Context) error {
		ok, err := q.SchemaReady(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("database migrations required")
		}
		return nil
	}
}
