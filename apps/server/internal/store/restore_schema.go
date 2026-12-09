package store

import (
	"context"
	"errors"
	"fmt"

	"danny.vn/trachuan/apps/server/migrations"
	"github.com/jackc/pgx/v5/pgconn"
)

const ErrAuthSchemaNotMigrated authorityFailure = "auth schema is not migrated; run migrate first"

func (q *Queries) requireCurrentAuthSchema(ctx context.Context) error {
	latest, err := migrations.LatestVersion()
	if err != nil {
		return err
	}
	var current int64
	err = q.db.QueryRow(ctx, `SELECT COALESCE(MAX(version_id),0) FROM goose_db_version WHERE is_applied`).Scan(&current)
	if err != nil {
		var missing *pgconn.PgError
		if errors.As(err, &missing) && missing.Code == "42P01" {
			return ErrAuthSchemaNotMigrated
		}
		return fmt.Errorf("read auth schema version: %w", err)
	}
	if current != latest {
		return ErrAuthSchemaNotMigrated
	}
	return nil
}
