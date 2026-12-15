package build

import "path/filepath"

func syntheticEvaluation(req EvaluationRequest) (EvaluationResult, error) {
	data, err := readTestDatabaseInputs(filepath.Dir(filepath.Dir(req.DumpPath)), req.ParserTable)
	if err != nil {
		return EvaluationResult{}, err
	}
	gaps, err := frozenGapTotals(data)
	if err != nil {
		return EvaluationResult{}, err
	}
	r := EvaluationResult{Restored: true, RetrievalRecipeStatus: "placeholder", Cases: []CaseResult{}, CaseSets: map[string]CaseSetMetrics{}, Gaps: gaps}
	versions := map[string]int{}
	var licensed []string
	for _, v := range data.versions {
		versions[v.Code]++
		if v.Access == "licensed" {
			licensed = append(licensed, v.Code)
		}
	}
	for _, set := range []string{"public", "licensed"} {
		r.CaseSets[set] = ComputeMetrics(r.Cases, set, versions)
	}
	callers, coverage := InvariantCallers(licensed)
	r.Invariant = InvariantResult{MixedCoverage: coverage, Pass: len(licensed) == 0}
	for _, name := range callers {
		c := InvariantCaller{Caller: name, Calibration: "not_applicable", Classes: map[string]InvariantClass{}, Pass: r.Invariant.Pass}
		if len(licensed) > 0 {
			c.Calibration = "unavailable"
		}
		for _, class := range InvariantClasses() {
			status := "not_applicable"
			if len(licensed) > 0 {
				status = "unavailable"
			}
			c.Classes[class] = InvariantClass{Status: status, Pass: c.Pass}
		}
		r.Invariant.Callers = append(r.Invariant.Callers, c)
	}
	return r, nil
}
