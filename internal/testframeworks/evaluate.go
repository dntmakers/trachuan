//go:build integration

package testframeworks

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/jackc/pgx/v5"
)

func Evaluate(ctx context.Context, conn *pgx.Conn, req build.EvaluationRequest) (build.EvaluationResult, error) {
	if req.InspectRestored != nil {
		if err := req.InspectRestored(ctx, conn); err != nil {
			return build.EvaluationResult{}, err
		}
	}
	result := build.EvaluationResult{RetrievalRecipeStatus: req.RetrievalRecipe["status"].(string), Restored: true, CaseSets: map[string]build.CaseSetMetrics{}}

	gaps, err := build.ReadEvaluationGaps(ctx, conn)
	if err != nil {
		return result, err
	}
	result.Gaps = gaps
	for _, c := range req.Cases {
		row := build.CaseResult{ID: c.ID, Adjudication: c.Adjudication, Target: c.Target, Code: c.Code, Version: c.Version, Access: c.Access, Negative: c.Negative, CaseSets: map[string]map[string]build.CaseOutcome{}, Results: map[string]map[string]build.CaseOutcome{}, Filter: map[string]string{}}
		for set, caller := range map[string]string{"public": "free-only", "licensed": "full"} {
			if c.Adjudication == "accepted" && (set == "licensed" || c.Negative || c.Access == "free") {
				modes := map[string]build.CaseOutcome{"open": {Rank: 1, Abstention: "answered"}, "filtered": {Rank: 1, Abstention: "answered"}}
				if c.Negative {
					modes = map[string]build.CaseOutcome{"open": {Abstention: "abstained"}}
				}
				row.Results[caller] = modes
				row.CaseSets[set] = modes
			}
			row.Filter[set] = build.CaseFilter(row, set)
		}
		result.Cases = append(result.Cases, row)
	}
	rows, err := conn.Query(ctx, `SELECT framework_code,access FROM framework_version`)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	versions := map[string]int{}
	var licensed []string
	for rows.Next() {
		var code, access string
		if err = rows.Scan(&code, &access); err != nil {
			return result, err
		}
		versions[code]++
		if access == "licensed" {
			licensed = append(licensed, code)
		}
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	for _, set := range []string{"public", "licensed"} {
		result.CaseSets[set] = build.ComputeMetrics(result.Cases, set, versions)
	}
	callers, coverage := build.InvariantCallers(licensed)
	result.Invariant.MixedCoverage = coverage
	result.Invariant.Pass = len(licensed) == 0
	for _, name := range callers {
		caller := build.InvariantCaller{Caller: name, Calibration: "not_applicable", Classes: map[string]build.InvariantClass{}, Pass: result.Invariant.Pass}
		status := "not_applicable"
		if len(licensed) > 0 {
			caller.Calibration = "unavailable"
			status = "unavailable"
		}
		for _, class := range build.InvariantClasses() {
			caller.Classes[class] = build.InvariantClass{Status: status, Pass: caller.Pass}
		}
		result.Invariant.Callers = append(result.Invariant.Callers, caller)
	}
	return result, nil
}
