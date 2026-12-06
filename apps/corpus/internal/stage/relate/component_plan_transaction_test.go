package relate

import (
	"context"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/chunk"
	"github.com/jackc/pgx/v5"
)

func TestComponentConsumers_UsePlanningTransaction(t *testing.T) {
	for _, planner := range []any{New(), chunk.New()} {
		if _, ok := planner.(interface {
			PlanInTransaction(context.Context, stage.Env, pgx.Tx, stage.Run) ([]stage.Item, error)
		}); !ok {
			t.Fatalf("%T does not use the planning transaction", planner)
		}
	}
}
