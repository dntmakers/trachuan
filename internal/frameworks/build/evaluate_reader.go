package build

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"danny.vn/trachuan/internal/exactjson"
)

func compareRelease(frozen *snapshotParseInputs, prev previousReport, report *EvaluationReport, cases []GoldenCase, four bool) *pairedEvidence {
	report.PreviousDiff = comparePrevious(report.Previous, prev, report.Cases, report.CaseCounts)
	if !four {
		return nil
	}
	evidence := pairedAbstention(frozen, prev, *report, cases)
	if !evidence.Pass {
		report.PreviousDiff.Pass = false
		report.PreviousDiff.Reason = evidence.Reason
		if report.Previous == nil {
			report.PreviousDiff.Status = "unavailable"
		}
	}
	return &evidence
}

type storedEvaluation struct {
	build   validatedBuild
	data    databaseInputs
	report  EvaluationReport
	raw     []byte
	sidecar []byte
}

func validateStoredEvaluation(ctx context.Context, base, rel string, frozen *snapshotParseInputs) error {
	_, err := readStoredEvaluation(ctx, base, rel, frozen)
	return err
}

func readStoredEvaluation(ctx context.Context, base, rel string, frozen *snapshotParseInputs) (storedEvaluation, error) {
	state := frozen.artifactState()
	expected, err := storedBuildRecipe(base, frozen)
	if err != nil {
		return storedEvaluation{}, err
	}
	vb, err := validatedBuildManifest(base, frozen, expected)
	if err != nil {
		return storedEvaluation{}, err
	}
	data, err := readDatabaseInputsContext(ctx, base, frozen, expected)
	if err != nil {
		return storedEvaluation{}, err
	}
	raw, err := state.read(base, "evaluate", "report.json")
	if err != nil {
		return storedEvaluation{}, err
	}
	var report EvaluationReport
	if json.Unmarshal(raw, &report) != nil || !exactjson.MatchesJSON(raw, report) {
		return storedEvaluation{}, fmt.Errorf("evaluation report mismatch")
	}
	if err = bindReport(frozen, report, rel, vb, data); err != nil {
		return storedEvaluation{}, err
	}
	for _, name := range []string{downstreamIdentityOutput, downstreamChangesOutput} {
		a, hashErr := state.hash(base, "build", name)
		if hashErr != nil {
			return storedEvaluation{}, hashErr
		}
		b, hashErr := state.hash(base, "evaluate", name)
		if hashErr != nil || a != b {
			return storedEvaluation{}, fmt.Errorf("evaluation downstream artifact mismatch")
		}
	}
	reference, prev, err := readPreviousReportFrozen(frozen, rel)
	if err != nil {
		return storedEvaluation{}, err
	}
	if !reflect.DeepEqual(reference, report.Previous) {
		return storedEvaluation{}, fmt.Errorf("evaluation previous report mismatch")
	}
	four := expected.Version == 4
	stored := report.PreviousDiff
	evidence := compareRelease(frozen, prev, &report, data.cases, four)
	var sidecar []byte
	if four {
		var readErr error
		sidecar, readErr = state.read(base, "evaluate", pairedAbstentionOutput)
		if readErr != nil || !exactjson.MatchesJSON(sidecar, evidence) {
			return storedEvaluation{}, fmt.Errorf("evaluation comparison mismatch")
		}
	}
	if !reflect.DeepEqual(stored, report.PreviousDiff) {
		return storedEvaluation{}, fmt.Errorf("evaluation comparison mismatch")
	}
	if report.QualityPass != qualityPass(report) {
		return storedEvaluation{}, fmt.Errorf("evaluation verdict mismatch")
	}
	return storedEvaluation{build: vb, data: data, report: report, raw: raw, sidecar: sidecar}, nil
}

func bindReport(frozen *snapshotParseInputs, r EvaluationReport, rel string, vb validatedBuild, data databaseInputs) error {
	m := vb.manifest
	mismatch := fmt.Errorf("evaluation report mismatch")
	if r.Version != 1 || r.Release != rel || !r.Restored || r.DumpSHA256 != m.Dump.SHA256 || r.BuildManifestSHA256 != digest(vb.raw) || r.CaseFileSHA256 != data.caseHash || r.ReviewSHA256 != frozen.outputs["trachuan/golden-review.yaml"] || !reflect.DeepEqual(r.CaseCounts, m.CaseCounts) || !reflect.DeepEqual(r.CaseCounts, CountGoldenCases(data.cases)) || !matchesEvaluatedCases(r.Cases, data.cases) {
		return mismatch
	}
	hashes := map[string]string{"build": RecipeSHA256(m.Recipe), "evaluate": RecipeSHA256(stepRecipe("evaluate"))}
	for name, step := range data.steps {
		hashes[name] = RecipeSHA256(step.Recipe)
	}
	if !reflect.DeepEqual(r.RecipeHashes, hashes) {
		return mismatch
	}
	if err := evidenceGates(frozen, r, data, vb); err != nil {
		return err
	}
	if r.RetrievalRecipeStatus != m.RetrievalRecipe["status"] || r.CalibrationSHA256 != m.CalibrationSHA256 {
		return mismatch
	}
	if vb.public == nil {
		if m.Recipe.Version != 2 || r.RetrievalRecipeStatus != "placeholder" || r.QualityPass || r.CalibrationSHA256 != "" || r.Threshold != nil || vb.entitled != nil {
			return mismatch
		}
	} else if r.RetrievalRecipeStatus != "measured" || r.Threshold == nil || *r.Threshold != vb.public.Threshold || (m.Recipe.Version == 4) != (vb.entitled != nil) {
		return mismatch
	}
	return nil
}

func matchesEvaluatedCases(rows []CaseResult, cases []GoldenCase) bool {
	if len(rows) != len(cases) {
		return false
	}
	for i, c := range cases {
		row := rows[i]
		if row.ID != c.ID || row.Target != c.Target || row.Code != c.Code || row.Version != c.Version || row.Access != c.Access || row.Adjudication != c.Adjudication || row.Negative != c.Negative {
			return false
		}
		for _, set := range []string{"public", "licensed"} {
			if row.Filter[set] != CaseFilter(row, set) {
				return false
			}
			if c.Adjudication != "accepted" {
				continue
			}
			results, exists := row.CaseSets[set]
			if exists != caseSetMember(row, set) || exists && (!completeOutcomes(results, row.Negative) || !reflect.DeepEqual(results, row.Results[callerFor(set)])) {
				return false
			}
		}
	}
	return true
}
