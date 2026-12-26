//go:build frameworksproof

package evaluate

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
)

func ScoreProofCases(ctx context.Context, e Searcher, cases []GoldenCase, controls []Control, open func(context.Context, GoldenCase) context.Context) ([]CaseResult, error) {
	index := controlIndex(controls)
	results := make([]CaseResult, 0, len(cases))
	for _, c := range cases {
		caseCtx := ctx
		if len(caseModes(c)) > 0 {
			caseCtx = open(ctx, c)
		}
		var hard error
		result := scoreCase(c, index, func(r serve.Request, caller serve.Caller) (serve.Response, error) {
			if hard != nil {
				return serve.Response{}, hard
			}
			if hard = ctx.Err(); hard != nil {
				return serve.Response{}, hard
			}
			response, err := e.Search(caseCtx, r, caller)
			if err != nil && !ProofSearchOutcome(ctx, err) {
				hard = err
			}
			return response, err
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if hard != nil {
			return nil, hard
		}
		results = append(results, result)
	}
	return results, nil
}

type ProofRequest struct {
	Request serve.Request
	Caller  serve.Caller
}

func ProofFreeRequests(c GoldenCase) []ProofRequest {
	var requests []ProofRequest
	for _, mode := range caseModes(c) {
		requests = append(requests, ProofRequest{Request: caseRequest(c, mode), Caller: freeCaller()})
	}
	return requests
}

func ProofCaseResult(c GoldenCase, results map[string]map[string]CaseOutcome) (CaseResult, bool) {
	if len(caseModes(c)) == 0 {
		return caseResult(c, results), len(results) == 0
	}
	return caseResult(c, results), build.ProofOutcomesComplete(results, c.Negative)
}
