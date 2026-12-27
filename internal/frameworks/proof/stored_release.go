//go:build frameworksproof

package proof

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"github.com/jackc/pgx/v5"
)

func readStoredRelease(ctx context.Context, tx pgx.Tx, table parse.Table, projection releaserow.Projection) (*releaserow.Row, error) {
	row, err := releaserow.Read(ctx, tx, table, projection)
	if err != nil {
		return nil, restoredMismatch(ctx, tx, err)
	}
	if err = checkStoredPair(row); err != nil {
		return nil, err
	}
	return row, nil
}

func checkStoredPair(row *releaserow.Row) error {
	return build.CheckProofPair(row.Index.Dense, build.StoredPair)
}
