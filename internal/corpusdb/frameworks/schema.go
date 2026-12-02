package frameworks

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

var ErrUnsupportedDimensions = errors.New("unsupported vector dimensions")

const applyLockName = "trachuan frameworks schema"

type DB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

//go:embed schema.sql
var schema string

//go:embed views.sql
var views string

//go:embed versions.sql
var versions string

//go:embed evidence.sql
var evidence string

//go:embed indexes.sql
var indexes string

func TablesSQL(version, dimensions int) (string, error) {
	ddl, err := ddlFor(version)
	if err != nil {
		return "", err
	}
	if dimensions != 1024 {
		return "", fmt.Errorf("dimensions %d: %w", dimensions, ErrUnsupportedDimensions)
	}
	return ddl.render(strings.ReplaceAll(schema, "{{dimensions}}", "1024"), version), nil
}

func ExecutableSQL(version int) (string, error) {
	ddl, err := ddlFor(version)
	if err != nil {
		return "", err
	}
	return views + versions + ddl.renderEvidence(evidence), nil
}

func IndexesSQL(version int) (string, error) {
	ddl, err := ddlFor(version)
	if err != nil {
		return "", err
	}
	return ddl.renderIndexes(indexes), nil
}

func rendered(version, dimensions int) (string, error) {
	tables, err := TablesSQL(version, dimensions)
	if err != nil {
		return "", err
	}
	executable, err := ExecutableSQL(version)
	if err != nil {
		return "", err
	}
	return tables + executable, nil
}

func Apply(ctx context.Context, db DB, dimensions int) error {
	return ApplyVersion(ctx, db, SchemaVersion, dimensions)
}

func ApplyVersion(ctx context.Context, db DB, version, dimensions int) error {
	if err := ApplyTablesVersion(ctx, db, version, dimensions); err != nil {
		return err
	}
	return ApplyIndexesVersion(ctx, db, version)
}

func ApplyTables(ctx context.Context, db DB, dimensions int) error {
	return ApplyTablesVersion(ctx, db, SchemaVersion, dimensions)
}

func ApplyTablesVersion(ctx context.Context, db DB, version, dimensions int) error {
	sql, err := rendered(version, dimensions)
	if err != nil {
		return err
	}
	guard, err := guardSQL(version)
	if err != nil {
		return err
	}
	lock := "SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('" + applyLockName + "',0));\n"
	if _, err := db.Exec(ctx, lock+guard+"\n"+sql); err != nil {
		return fmt.Errorf("apply frameworks schema version %d (requires vector extension): %w", version, err)
	}
	return nil
}

func ApplyIndexes(ctx context.Context, db DB) error {
	return ApplyIndexesVersion(ctx, db, SchemaVersion)
}

func ApplyIndexesVersion(ctx context.Context, db DB, version int) error {
	sql, err := IndexesSQL(version)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, sql); err != nil {
		return fmt.Errorf("create frameworks indexes: %w", err)
	}
	return nil
}

func SchemaSHA256(version, dimensions int) (string, error) {
	sql, err := rendered(version, dimensions)
	if err != nil {
		return "", err
	}
	idx, err := IndexesSQL(version)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(sql + idx))
	return hex.EncodeToString(sum[:]), nil
}
