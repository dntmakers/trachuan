package lawreview

import (
	"context"
	"errors"
	"fmt"
	"time"

	"danny.vn/trachuan/internal/pgdrop"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const scratchLock = `SELECT pg_advisory_lock(hashtextextended('lawreview-scratch-namespace',0))`
const scratchUnlock = `SELECT pg_advisory_unlock(hashtextextended('lawreview-scratch-namespace',0))`

type scratchAdmin interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Close(context.Context) error
}

func createScratch(ctx context.Context, admin *pgx.Conn, template, name, marker string) (uint32, error) {
	return createScratchWithRecovery(ctx, admin, admin.Config().Copy(), template, name, marker)
}

func scratchNameConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "42P04" || pgErr.Code == "23505")
}

func createScratchWithRecovery(ctx context.Context, admin scratchAdmin, cfg *pgx.ConnConfig, template, name, marker string) (uint32, error) {
	createCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(createCtx, scratchLock); err != nil {
		return 0, fmt.Errorf("lock scratch namespace: %w", err)
	}
	locked := true
	defer func() {
		if locked {
			unlockCtx, unlockCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer unlockCancel()
			_, _ = admin.Exec(unlockCtx, scratchUnlock)
		}
	}()
	var exists bool
	if err := admin.QueryRow(createCtx, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil {
		return 0, fmt.Errorf("inspect scratch name: %w", err)
	}
	if exists {
		return 0, fmt.Errorf("scratch database already exists")
	}
	var oid uint32
	fail := func(err error) (uint32, error) {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer closeCancel()
		closeErr := admin.Close(closeCtx)
		locked = false
		return 0, errors.Join(err, closeErr, recoverScratch(cfg, name, oid))
	}
	if _, err := admin.Exec(createCtx, `CREATE DATABASE `+ident+` WITH TEMPLATE `+pgx.Identifier{template}.Sanitize()+` ALLOW_CONNECTIONS false`); err != nil {
		if scratchNameConflict(err) {
			return 0, fmt.Errorf("scratch database already exists: %w", err)
		}
		return fail(fmt.Errorf("create scratch database: %w", err))
	}
	if err := admin.QueryRow(createCtx, `SELECT oid FROM pg_catalog.pg_database WHERE datname=$1`, name).Scan(&oid); err != nil {
		return fail(fmt.Errorf("identify created scratch database %s: %w", name, err))
	}
	var quoted string
	if err := admin.QueryRow(createCtx, `SELECT quote_literal($1::text)`, marker).Scan(&quoted); err != nil {
		return fail(fmt.Errorf("quote scratch marker: %w", err))
	}
	if _, err := admin.Exec(createCtx, `COMMENT ON DATABASE `+ident+` IS `+quoted); err != nil {
		return fail(fmt.Errorf("mark scratch database: %w", err))
	}
	var released bool
	if err := admin.QueryRow(createCtx, scratchUnlock).Scan(&released); err != nil {
		return fail(fmt.Errorf("unlock scratch namespace: %w", err))
	}
	if !released {
		return fail(fmt.Errorf("scratch namespace lock was lost"))
	}
	locked = false
	if _, err := admin.Exec(createCtx, `REVOKE ALL ON DATABASE `+ident+` FROM PUBLIC`); err != nil {
		return fail(fmt.Errorf("restrict scratch database: %w", err))
	}
	if _, err := admin.Exec(createCtx, `ALTER DATABASE `+ident+` ALLOW_CONNECTIONS true`); err != nil {
		return fail(fmt.Errorf("enable scratch database: %w", err))
	}
	return oid, nil
}

func recoverScratch(cfg *pgx.ConnConfig, name string, expected uint32) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg.Copy())
	if err != nil {
		return fmt.Errorf("connect scratch recovery: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err = conn.Exec(ctx, scratchLock); err != nil {
		return fmt.Errorf("lock scratch recovery: %w", err)
	}
	var oid uint32
	var owned bool
	err = conn.QueryRow(ctx, `SELECT oid,datdba=(SELECT oid FROM pg_catalog.pg_roles WHERE rolname=current_user) FROM pg_catalog.pg_database WHERE datname=$1`, name).Scan(&oid, &owned)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect scratch recovery: %w", err)
	}
	if !owned || (expected != 0 && oid != expected) {
		return fmt.Errorf("scratch database recovery identity mismatch")
	}
	return dropScratchByOID(ctx, conn, name, oid)
}

func dropScratchByOID(ctx context.Context, admin *pgx.Conn, name string, oid uint32) error {
	var found uint32
	var owned bool
	if err := admin.QueryRow(ctx, `SELECT oid,datdba=(SELECT oid FROM pg_catalog.pg_roles WHERE rolname=current_user) FROM pg_catalog.pg_database WHERE datname=$1`, name).Scan(&found, &owned); err != nil {
		return fmt.Errorf("inspect scratch database: %w", err)
	}
	if found != oid || !owned {
		return fmt.Errorf("scratch database identity mismatch")
	}
	if err := pgdrop.DropOnly(ctx, admin, name); err != nil {
		return fmt.Errorf("drop scratch database: %w", err)
	}
	return nil
}
