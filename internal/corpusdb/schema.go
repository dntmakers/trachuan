package corpusdb

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"danny.vn/trachuan/internal/corpuscompat"
	"github.com/jackc/pgx/v5/pgconn"
)

const SchemaVersion = 9

const applyLockName = "trachuan corpus schema"

func SupportedSchemaVersions() []int {
	versions := make([]int, 0)
	for schemaVersion := 4; ; schemaVersion++ {
		if _, err := corpuscompat.LookupLaw(schemaVersion); err != nil {
			return versions
		}
		versions = append(versions, schemaVersion)
	}
}

const SparseDimensions = 1048576

var ErrUnsupportedDimensions = errors.New("unsupported vector dimensions")

type DB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

//go:embed schema.sql
var schema string

//go:embed ann.sql
var ann string

func rendered(dimensions int) (string, error) {
	if dimensions != 1024 {
		return "", fmt.Errorf("dimensions %d: %w", dimensions, ErrUnsupportedDimensions)
	}
	return strings.Replace(schema, "{{dimensions}}", "1024", 1), nil
}

func Apply(ctx context.Context, db DB, dimensions int) error {
	if err := ApplyTables(ctx, db, dimensions); err != nil {
		return err
	}
	return ApplyIndexes(ctx, db)
}

func applyLocked(ctx context.Context, db DB, sql string) (pgconn.CommandTag, error) {
	lock := "SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('" + applyLockName + "',0));\n"
	return db.Exec(ctx, lock+sql)
}

func ApplyTables(ctx context.Context, db DB, dimensions int) error {
	sql, err := rendered(dimensions)
	if err != nil {
		return err
	}
	if _, err := applyLocked(ctx, db, sql); err != nil {
		return fmt.Errorf("apply corpus schema (requires vector and ltree extensions): %w", err)
	}
	return nil
}

func ApplyIndexes(ctx context.Context, db DB) error {
	if _, err := applyLocked(ctx, db, ann); err != nil {
		return fmt.Errorf("create ANN index: %w", err)
	}
	return nil
}

func SchemaSHA256(dimensions int) (string, error) {
	sql, err := rendered(dimensions)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(sql + ann))
	return hex.EncodeToString(sum[:]), nil
}
