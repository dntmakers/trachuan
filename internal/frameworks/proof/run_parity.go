//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"reflect"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/serve"
)

const parityGate = "free_only_parity"

var errNoParityRequest = codedSentinel{message: "no request to compare", code: CodeEvidence}

type TraceSearcher interface {
	TraceSearch(context.Context, serve.Request, serve.Caller) (serve.SearchTrace, error)
}

type ParitySide struct {
	Engine  TraceSearcher
	Vectors *VectorLog
	Public  build.CalibrationRecord
}

type freeRanking struct {
	refused     bool
	request     serve.TraceRequest
	lookup      bool
	decision    string
	order       []serve.TracedRank
	firstCosine *float64
	threshold   *float64
}

func FreeOnlyParity(ctx context.Context, pool string, cases []build.GoldenCase, two, four ParitySide) (GateResult, error) {
	equal, compared := samePublicCalibration(two.Public, four.Public), 0
	for _, item := range cases {
		for _, search := range evaluate.ProofFreeRequests(item) {
			before, err := two.rank(ctx, item, search)
			if err != nil {
				return GateResult{}, err
			}
			after, err := four.rank(ctx, item, search)
			if err != nil {
				return GateResult{}, err
			}
			equal = equal && reflect.DeepEqual(before, after)
			compared++
		}
	}
	if compared == 0 {
		return GateResult{}, errNoParityRequest
	}
	if equal {
		return GateResult{Gate: parityGate, Key: pool, Pass: true}, nil
	}
	return GateResult{Gate: parityGate, Key: pool, Reason: CodeFreeOnlyParity}, nil
}

func (s ParitySide) rank(ctx context.Context, item build.GoldenCase, search evaluate.ProofRequest) (freeRanking, error) {
	trace, err := s.Engine.TraceSearch(s.Vectors.Case(ctx, item), search.Request, search.Caller)
	switch {
	case ctx.Err() != nil:
		return freeRanking{}, ctx.Err()
	case errors.Is(err, serve.ErrTraceDisagreement):
		return freeRanking{}, fail(CodeEvidence, err)
	case err != nil:
		return freeRanking{}, restoredFailure(ctx, err)
	case trace.Err != nil && !evaluate.ProofSearchOutcome(ctx, trace.Err):
		return freeRanking{}, restoredFailure(ctx, trace.Err)
	case trace.Err != nil:
		return freeRanking{refused: true}, nil
	}
	return freeRanking{
		request: trace.Request, lookup: trace.Lookup, decision: trace.Decision, order: trace.Order,
		firstCosine: trace.FirstCosine, threshold: trace.Threshold,
	}, nil
}

func samePublicCalibration(two, four build.CalibrationRecord) bool {
	two.EngineRecipeSHA256, four.EngineRecipeSHA256 = "", ""
	return reflect.DeepEqual(two, four)
}
