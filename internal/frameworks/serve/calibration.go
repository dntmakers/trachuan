package serve

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type calibrationObservation struct {
	cosine *float64
	lookup bool
}

func (e *Engine) CalibrationSearch(ctx context.Context, query string) (*float64, bool, error) {
	observation := &calibrationObservation{}
	_, err := e.search(ctx, Request{Query: query, Limit: 8}, Caller{Readable: func(_ string, access string) bool { return access == "free" }}, observation)
	if err != nil {
		return nil, false, err
	}
	return observation.cosine, observation.lookup, nil
}

func (e *Engine) CalibrationRecipeHash() string {
	return steprecipe.CalibrationHash(steprecipe.Retrieval(e.recipe), e.dense, e.lexical)
}
