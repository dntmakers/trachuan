package batchapi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const sessionReleaseTimeout = 10 * time.Second

func ReleaseSessionLock(ctx context.Context, conn *pgx.Conn, unlock string, key int64, name string) error {
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sessionReleaseTimeout)
	defer cancel()
	var released bool
	err := conn.QueryRow(releaseCtx, unlock, key).Scan(&released)
	gone := err != nil && !errors.Is(err, context.DeadlineExceeded) && sessionGone(conn, err)
	closeErr := conn.Close(releaseCtx)
	switch {
	case gone:
		return nil
	case err != nil:
		return errors.Join(fmt.Errorf("release %s: %w", name, err), closeErr)
	case !released:
		return errors.Join(fmt.Errorf("release %s: the session did not hold it", name), closeErr)
	case closeErr != nil:
		return fmt.Errorf("close %s connection: %w", name, closeErr)
	}
	return nil
}

func sessionGone(conn *pgx.Conn, err error) bool {
	if conn.IsClosed() {
		return true
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	severity := pgErr.SeverityUnlocalized
	if severity == "" {
		severity = pgErr.Severity
	}
	return severity == "FATAL" || severity == "PANIC" || strings.HasPrefix(pgErr.Code, "08") || pgErr.Code == "57P01" || pgErr.Code == "57P02" || pgErr.Code == "57P03"
}
