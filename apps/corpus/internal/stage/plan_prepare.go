package stage

import (
	"context"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

type preparedPlanner interface {
	PreparePlan(context.Context, Env, Run) (any, error)
	PlanPrepared(context.Context, Env, pgx.Tx, Run, any) ([]Item, error)
}

func verifyPlanRecipes(snapshot Snapshot, st Stage, in StageInput, compiled map[string]string) error {
	if err := checkRecipe(snapshot, in.Stage, st.Recipe(snapshot)); err != nil {
		return err
	}
	for name, recipe := range compiled {
		if frozen, ok := snapshot.Recipes[name]; ok && frozen != recipe {
			return &RecipeError{Stage: name}
		}
	}
	return nil
}

func prepareStagePlan(ctx context.Context, env Env, st Stage, in StageInput, compiled map[string]string) (any, error) {
	planner, ok := st.(preparedPlanner)
	if !ok {
		return nil, nil
	}
	row, err := store.New(env.DB).GetBatchRun(ctx, in.RunID)
	if err != nil {
		return nil, fmt.Errorf("read run for planning: %w", err)
	}
	if int(row.Generation) != in.Generation {
		return nil, ErrSuperseded
	}
	if row.State == "cancelling" || row.State == "cancelled" {
		return nil, nil
	}
	var snapshot Snapshot
	if err = json.Unmarshal(row.Snapshot, &snapshot); err != nil {
		return nil, fmt.Errorf("decode run snapshot: %w", err)
	}
	if err = verifyPlanRecipes(snapshot, st, in, compiled); err != nil {
		return nil, err
	}
	prepared, err := planner.PreparePlan(ctx, env, Run{ID: row.ID, Country: row.Country, Rel: row.Rel, Generation: int(row.Generation), Snapshot: snapshot})
	if err != nil {
		return nil, fmt.Errorf("prepare stage %s: %w", in.Stage, err)
	}
	return prepared, nil
}
