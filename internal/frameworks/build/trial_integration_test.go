//go:build integration

package build_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type trialQuery struct{}

func (trialQuery) Recipe(context.Context) (embedding.Recipe, error) {
	return embedding.QueryRecipe1(), nil
}
func (trialQuery) Embed(_ context.Context, text string) (embedding.Vector, error) {
	r := embedding.QueryRecipe1()
	v := make([]float32, r.Dimensions)
	v[0] = 1
	switch text {
	case "Explain nist80053 AC-1?":
		v[0], v[1] = .6, .8
	case "absent":
		v[0], v[1] = 0, 1
	}
	return embedding.Vector{Values: v, TokenCount: 1, RecipeHash: r.Hash()}, nil
}

func openTrialEngine(ctx context.Context, conn *pgx.Conn, key []byte) (evaluate.Engine, func(), error) {
	config, err := pgxpool.ParseConfig(conn.Config().ConnString())
	if err != nil {
		return nil, nil, err
	}
	config.ConnConfig = conn.Config().Copy()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, nil, err
	}
	e, err := serve.Open(ctx, pool, trialQuery{}, serve.Options{Pair: serve.PinWriter(testfixture.EmbeddedRegistry()), ParserTable: parse.Default(), CursorKey: key})
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return e, pool.Close, nil
}

type filteredFailure struct{ *serve.Engine }

func (e filteredFailure) Search(ctx context.Context, req serve.Request, c serve.Caller) (serve.Response, error) {
	if len(req.Filters) > 0 && req.Query == "NIST AC-1 body" {
		return serve.Response{}, serve.ErrUnavailable
	}
	return e.Engine.Search(ctx, req, c)
}

func TestTrialRetrievalFour_RestoredDump(t *testing.T) {
	calibrate := func(ctx context.Context, conn *pgx.Conn) (build.CalibrationEngine, func(), error) {
		return openTrialEngine(ctx, conn, make([]byte, 32))
	}
	open := evaluate.Opener(openTrialEngine)
	run := func(ctx context.Context, req build.EvaluationRequest, copies []*pgx.Conn) (build.EvaluationResult, error) {
		var next atomic.Int32
		restore := func(ctx context.Context, _ build.DatabaseRequest, _ string, _ bool, use func(context.Context, *pgx.Conn) error) error {
			i := int(next.Add(1)) - 1
			if i >= len(copies) {
				return fmt.Errorf("unexpected restore")
			}
			return use(ctx, copies[i])
		}
		return evaluate.Restored(ctx, req, restore, open)
	}
	t.Run("all free", func(t *testing.T) { build.TrialRetrievalFourForTest(t, true, false, calibrate, run) })
	t.Run("mixed", func(t *testing.T) { build.TrialRetrievalFourForTest(t, false, false, calibrate, run) })
	t.Run("all free filtered error", func(t *testing.T) {
		open = func(ctx context.Context, conn *pgx.Conn, key []byte) (evaluate.Engine, func(), error) {
			e, closeEngine, err := openTrialEngine(ctx, conn, key)
			if err != nil {
				return nil, nil, err
			}
			return filteredFailure{e.(*serve.Engine)}, closeEngine, nil
		}
		build.TrialRetrievalFourForTest(t, true, true, calibrate, run)
	})
}
