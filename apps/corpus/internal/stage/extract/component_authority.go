package extract

import (
	"context"
	"errors"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

type componentItem = membership.ComponentItem

func captureComponentAuthority(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) (componentItem, error) {
	var empty componentItem
	tx, err := env.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return empty, fmt.Errorf("begin component authority: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := store.New(tx)
	if err = verifyComponentRun(ctx, q, run); err != nil {
		return empty, err
	}
	planned, err := q.GetPlannedItemInputHash(ctx, store.GetPlannedItemInputHashParams{RunID: run.ID, Stage: "extract", ItemKey: item.Key})
	if err != nil {
		return empty, fmt.Errorf("read planned component item: %w", err)
	}
	if planned == nil || *planned != item.InputHash {
		return empty, fmt.Errorf("planned component input changed")
	}
	identity, err := q.GetComponentPlannedIdentity(ctx, store.GetComponentPlannedIdentityParams{RunID: run.ID, ItemKey: item.Key})
	if err != nil {
		return empty, fmt.Errorf("read planned component action: %w", err)
	}
	if identity.RecipeHash == nil || *identity.RecipeHash != run.Snapshot.Recipes["extract"] {
		return empty, fmt.Errorf("planned component recipe changed")
	}
	component, err := membership.NewPlannedComponent(identity.ComponentAction, identity.ComponentScopeHash, identity.ComponentFetchSha256)
	if err != nil {
		return empty, err
	}
	current, err := membership.ReadComponentItem(ctx, q, run.ID, run.Snapshot.SourceList, run.Snapshot.Stages, run.Snapshot.Recipes["fetch"], item.Key, component)
	var pending *membership.PendingFetchError
	if errors.As(err, &pending) {
		return empty, stage.Retryable(err)
	}
	if err != nil {
		return empty, err
	}
	if err = tx.Commit(ctx); err != nil {
		return empty, fmt.Errorf("commit component authority: %w", err)
	}
	return current, nil
}

func checkComponentCurrent(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, expected componentItem) error {
	actual, err := captureComponentAuthority(ctx, env, run, item)
	if err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("%w: scope changed while the component was processed", membership.ErrComponentChanged)
	}
	return nil
}
