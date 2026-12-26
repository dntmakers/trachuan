package evaluate

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/serve"
)

type Searcher interface {
	Search(context.Context, serve.Request, serve.Caller) (serve.Response, error)
}

func retentionModes() []string { return []string{"open", "filtered"} }

func retainsFreeHit(c GoldenCase) bool {
	return c.Adjudication == "accepted" && !c.Negative && c.Access == "free"
}

func mixedCaller(licensed string) serve.Caller {
	return serve.Caller{Readable: func(code, access string) bool { return access == "free" || code == licensed }}
}

func retentionRank(ctx context.Context, engine Searcher, c GoldenCase, mode string, caller serve.Caller) (int, error) {
	response, err := engine.Search(ctx, caseRequest(c, mode), caller)
	return caseOutcome(c, response, err, nil).Rank, err
}

func retentionFailures(ctx context.Context, engine Engine, cases []GoldenCase, scored []CaseResult, caller serve.Caller) []InvariantFailure {
	var failures []InvariantFailure
	for i, c := range cases {
		if !retainsFreeHit(c) {
			continue
		}
		for _, mode := range retentionModes() {
			free := scored[i].CaseSets["public"][mode]
			if free.Rank == 0 && !free.Error {
				continue
			}
			full := scored[i].CaseSets["licensed"][mode]
			hit := !free.Error && !full.Error && full.Rank > 0 && full.Rank <= 8
			if caller.Readable != nil {
				rank, err := retentionRank(ctx, engine, c, mode, caller)
				hit = hit && err == nil && rank > 0
			}
			if !hit {
				failures = append(failures, InvariantFailure{Operation: "free_hit_retention", Class: "body_index", CaseID: c.ID, Mode: mode})
			}
		}
	}
	return failures
}

func checkRetention(ctx context.Context, engine Engine, req EvaluationRequest, rows []CaseResult, result *InvariantResult) {
	for i := range result.Callers {
		r := &result.Callers[i]
		caller := serve.Caller{}
		if r.Caller != "free-only" {
			caller = mixedCaller(r.Caller)
		}
		failures := retentionFailures(ctx, engine, req.Cases, rows, caller)
		if len(failures) > 0 {
			r.Failures = append(r.Failures, failures...)
			r.Pass = false
			result.Pass = false
			class := r.Classes["body_index"]
			if class.Status != "not_applicable" {
				class.Pass = false
				r.Classes["body_index"] = class
			}
		}
	}
}
