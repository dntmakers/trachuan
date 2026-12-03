//go:build integration

package serve

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/build"
)

func (d fixtureDatabase) Evaluate(ctx context.Context, req build.EvaluationRequest) (build.EvaluationResult, error) {
	if req.InspectRestored != nil {
		if err := req.InspectRestored(ctx, d.conn); err != nil {
			return build.EvaluationResult{}, err
		}
	}
	return build.EvaluationResult{RetrievalRecipeStatus: "placeholder"}, nil
}
