package migrate

import (
	"context"
	"errors"
	"fmt"

	"danny.vn/trachuan/apps/server/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func Up(ctx context.Context, url string) error {
	config, err := pgx.ParseConfig(url)
	if err != nil {
		return fmt.Errorf("parse auth database URL: %w", err)
	}
	db := stdlib.OpenDB(*config)
	defer func() { _ = db.Close() }()
	var database, current, session, owner string
	if err := db.QueryRowContext(ctx, `SELECT pg_catalog.current_database(), current_user, session_user, pg_catalog.pg_get_userbyid(datdba)
FROM pg_catalog.pg_database WHERE datname OPERATOR(pg_catalog.=) pg_catalog.current_database()`).Scan(&database, &current, &session, &owner); err != nil {
		return fmt.Errorf("read auth migration owner: %w", err)
	}
	if !migrationOwnerAllowed(database, current, session, owner) {
		return errors.New("auth migration requires database owner")
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		return fmt.Errorf("prepare auth migrations: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply auth migrations: %w", err)
	}
	return nil
}

func migrationOwnerAllowed(database, current, session, owner string) bool {
	return current != "" && current == session && current == owner && (database != "auth" || current == "auth_owner")
}
