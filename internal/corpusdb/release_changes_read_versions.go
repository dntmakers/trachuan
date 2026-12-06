package corpusdb

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"danny.vn/trachuan/internal/corpuscompat"
	"danny.vn/trachuan/internal/releasechanges"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func projectionCountColumns(schemaVersion, projectionVersion int) (string, error) {
	compatibility, err := corpuscompat.LookupLaw(schemaVersion)
	if err != nil {
		return "", fmt.Errorf("unsupported corpus schema %d: %w", schemaVersion, err)
	}
	if !slices.Contains(compatibility.ProjectionVersions, projectionVersion) {
		return "", fmt.Errorf("projection version %d is unsupported for corpus schema %d", projectionVersion, schemaVersion)
	}
	columns, err := releasechanges.CountColumnsForVersion(projectionVersion)
	if err != nil {
		return "", fmt.Errorf("projection version %d: %w", projectionVersion, err)
	}
	return columns, nil
}

func validateProjectionTableColumns(schemaVersion, projectionVersion int, actual []string) error {
	if _, err := projectionCountColumns(schemaVersion, projectionVersion); err != nil {
		return err
	}
	kinds, err := releasechanges.KindsForVersion(projectionVersion)
	if err != nil {
		return fmt.Errorf("projection version %d: %w", projectionVersion, err)
	}
	expected := []string{"singleton", "version", "country", "release", "predecessor", "predecessor_identity_hash", "baseline"}
	expected = append(expected, kinds...)
	expected = append(expected, "digest")
	if !slices.Equal(actual, expected) {
		return fmt.Errorf("projection table columns %v do not match schema %d projection %d columns %v", actual, schemaVersion, projectionVersion, expected)
	}
	return nil
}

func readProjectionTableColumns(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT column_name FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='release_change_set' ORDER BY ordinal_position`)
	if err != nil {
		return nil, projectionReadError("read projection table columns", err)
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var column string
		err = rows.Scan(&column)
		if err != nil {
			return nil, invalidProjection("read projection table columns: %w", err)
		}
		columns = append(columns, column)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read projection table columns: %w", err)
	}
	return columns, nil
}

func readProjectionSchemaVersion(ctx context.Context, tx pgx.Tx) (int, error) {
	var schemaVersion int
	err := tx.QueryRow(ctx, `SELECT schema_version FROM release WHERE singleton`).Scan(&schemaVersion)
	if err != nil {
		return 0, projectionReadError("read corpus schema version", err)
	}
	if _, err = corpuscompat.LookupLaw(schemaVersion); err != nil {
		return 0, invalidProjection("unsupported corpus schema version: %w", err)
	}
	return schemaVersion, nil
}

func readProjectionVersion(ctx context.Context, tx pgx.Tx) (int, int, error) {
	var projectionVersion, setCount int
	err := tx.QueryRow(ctx, `SELECT version,count(*) OVER () FROM release_change_set`).Scan(&projectionVersion, &setCount)
	if err != nil {
		return 0, 0, projectionReadError("read projection version", err)
	}
	return projectionVersion, setCount, nil
}

func projectionReadError(operation string, err error) error {
	var scanErr pgx.ScanArgError
	var pgErr *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &scanErr) || (errors.As(err, &pgErr) && pgErr.Code == "42P01") {
		return invalidProjection("%s: %w", operation, err)
	}
	return fmt.Errorf("%s: %w", operation, err)
}
