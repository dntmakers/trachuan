//go:build integration

package evaluate

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func verifyRestored(ctx context.Context, conn *pgx.Conn, req EvaluationRequest) error {
	_, err := verifyRestoredVersion(ctx, conn, req)
	return err
}
