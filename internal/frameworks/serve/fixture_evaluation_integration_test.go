//go:build integration

package serve

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/testframeworks"
)

func (d fixtureDatabase) Evaluate(ctx context.Context, req build.EvaluationRequest) (build.EvaluationResult, error) {
	return testframeworks.Evaluate(ctx, d.conn, req)
}
