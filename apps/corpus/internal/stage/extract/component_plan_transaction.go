package extract

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

func (s *Stage) PlanInTransaction(ctx context.Context, env stage.Env, tx pgx.Tx, run stage.Run) ([]stage.Item, error) {
	if run.Snapshot.ExtractRecordContract != stage.ExtractRecordComponentsV2 {
		return s.Plan(ctx, env, run)
	}
	return s.planComponents(ctx, env, run, store.New(tx), nil)
}

func (s *Stage) PlanPrepared(ctx context.Context, env stage.Env, tx pgx.Tx, run stage.Run, prepared any) ([]stage.Item, error) {
	if run.Snapshot.ExtractRecordContract != stage.ExtractRecordComponentsV2 {
		return s.PlanInTransaction(ctx, env, tx, run)
	}
	plan, ok := prepared.(*componentPrepared)
	if !ok || plan == nil {
		return nil, fmt.Errorf("missing prepared component plan")
	}
	return s.planComponents(ctx, env, run, store.New(tx), plan)
}

func (s *Stage) planComponentTransaction(ctx context.Context, env stage.Env, run stage.Run) ([]stage.Item, error) {
	tx, err := env.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return nil, fmt.Errorf("begin component planning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := store.New(tx)
	if err = verifyComponentRun(ctx, q, run); err != nil {
		return nil, err
	}
	items, err := s.planComponents(ctx, env, run, q, nil)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit component planning: %w", err)
	}
	return items, nil
}

func verifyComponentRun(ctx context.Context, q *store.Queries, run stage.Run) error {
	row, err := q.GetControlRunForUpdate(ctx, run.ID)
	if err != nil {
		return fmt.Errorf("load locked component run: %w", err)
	}
	if int(row.Generation) != run.Generation {
		return stage.ErrSuperseded
	}
	var stored stage.Snapshot
	if err = json.Unmarshal(row.Snapshot, &stored); err != nil {
		return fmt.Errorf("decode frozen run snapshot: %w", err)
	}
	a, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	b, err := json.Marshal(run.Snapshot)
	if err != nil {
		return err
	}
	if !bytes.Equal(a, b) {
		return fmt.Errorf("component run snapshot changed")
	}
	return nil
}
