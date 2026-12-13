package stage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sourcegate"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/attempt"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errBatchCancelling = errors.New("batch cancelling")

func ssoStage(country, stage string) bool {
	return country == "sg" && (stage == "discover" || stage == "expand" || stage == "fetch")
}

func classifySSOError(ctx context.Context, pool *pgxpool.Pool, in BatchInput, processErr error) (bool, bool, error) {
	if errors.Is(processErr, sourcegate.ErrSourcePaused) {
		fenceCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := ssoDenialFence(fenceCtx, pool, in); err != nil {
			return true, false, err
		}
		return true, false, processErr
	}
	if err := ctx.Err(); err != nil {
		return true, false, err
	}
	if errors.Is(processErr, ledger.ErrFence) {
		if err := ssoBatchFence(ctx, pool, in); errors.Is(err, errBatchCancelling) {
			return true, true, nil
		} else if err != nil {
			return true, false, err
		}
		return true, false, ErrSuperseded
	}
	if errors.Is(processErr, ErrSuperseded) {
		return true, false, ErrSuperseded
	}
	if errors.Is(processErr, ledger.ErrBudget) || errors.Is(processErr, attempt.ErrDuplicate) {
		return true, false, processErr
	}
	if errors.Is(processErr, admission.ErrWindowClosed) {
		if err := ssoWindowClose(ctx, pool, in); err != nil {
			return true, false, err
		}
		if err := ctx.Err(); err != nil {
			return true, false, err
		}
		return true, true, nil
	}
	return false, false, nil
}

func ssoWindowClose(ctx context.Context, pool *pgxpool.Pool, in BatchInput) error {
	var state string
	err := pool.QueryRow(ctx, `UPDATE run SET state=CASE WHEN state='running' THEN 'cancelling' ELSE state END, updated_at=now() WHERE id=$1 AND country='sg' AND generation=$2 AND state IN ('running','cancelling','cancelled') RETURNING state`, in.RunID, in.Generation).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSuperseded
	}
	if err != nil {
		return fmt.Errorf("close SSO window: %w", err)
	}
	return nil
}

func ssoDenialFence(ctx context.Context, pool *pgxpool.Pool, in BatchInput) error {
	var generation int
	err := pool.QueryRow(ctx, `SELECT generation FROM run WHERE id=$1 AND country='sg'`, in.RunID).Scan(&generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSuperseded
	}
	if err != nil {
		return fmt.Errorf("check SSO denial fence: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if generation != in.Generation {
		return ErrSuperseded
	}
	return nil
}

func ssoBatchFence(ctx context.Context, pool *pgxpool.Pool, in BatchInput) error {
	var generation int
	var state string
	if err := pool.QueryRow(ctx, `SELECT generation,state FROM run WHERE id=$1 AND country='sg'`, in.RunID).Scan(&generation, &state); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSuperseded
		}
		return fmt.Errorf("check SSO batch fence: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if generation != in.Generation {
		return ErrSuperseded
	}
	if state == "cancelling" || state == "cancelled" {
		return errBatchCancelling
	}
	if state != "running" {
		return ErrSuperseded
	}
	return nil
}
