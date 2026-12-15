package build

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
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

func validateStoredEvaluation(ctx context.Context, base, rel string, frozen *snapshotParseInputs) error {
	state := frozen.artifactState()
	expected, err := storedBuildRecipe(base, frozen)
	if err != nil || expected.Version == 2 {
		return err
	}
	vb, err := validatedBuildManifest(base, frozen, expected)
	if err != nil {
		return err
	}
	data, err := readDatabaseInputsContext(ctx, base, frozen)
	if err != nil {
		return err
	}
	raw, err := state.read(base, "evaluate", "report.json")
	if err != nil {
		return err
	}
	var report EvaluationReport
	if json.Unmarshal(raw, &report) != nil || !exactWire(raw, report) || !validFourReport(report, rel, vb, data, frozen.outputs["trachuan/golden-review.yaml"]) {
		return fmt.Errorf("evaluation report mismatch")
	}
	for _, name := range []string{downstreamIdentityOutput, downstreamChangesOutput} {
		a, hashErr := state.hash(base, "build", name)
		if hashErr != nil {
			return hashErr
		}
		b, hashErr := state.hash(base, "evaluate", name)
		if hashErr != nil || a != b {
			return fmt.Errorf("evaluation downstream artifact mismatch")
		}
	}
	reference, prev, err := readPreviousReportFrozen(frozen, rel)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(reference, report.Previous) {
		return fmt.Errorf("evaluation previous report mismatch")
	}
	stored := report.PreviousDiff
	evidence := compareRelease(frozen, prev, &report, data.cases, true)
	sidecar, err := state.read(base, "evaluate", pairedAbstentionOutput)
	if err != nil || !exactWire(sidecar, evidence) || !reflect.DeepEqual(stored, report.PreviousDiff) || report.QualityPass != qualityPass(report) {
		return fmt.Errorf("evaluation comparison mismatch")
	}
	return nil
}

func validFourReport(r EvaluationReport, rel string, vb validatedBuild, data databaseInputs, reviewHash string) bool {
	m := vb.manifest
	if r.Version != 1 || r.Release != rel || !r.Restored || r.RetrievalRecipeStatus != "measured" || r.DumpSHA256 != m.Dump.SHA256 || r.BuildManifestSHA256 != digest(vb.raw) ||
		r.CalibrationSHA256 != m.CalibrationSHA256 || r.Threshold == nil || vb.public == nil || vb.entitled == nil || *r.Threshold != vb.public.Threshold || r.CaseFileSHA256 != data.caseHash || r.ReviewSHA256 != reviewHash ||
		r.Downstream.IdentitySHA256 != m.Downstream.IdentitySHA256 || r.Downstream.ChangesSHA256 != m.Downstream.ChangesSHA256 || r.Downstream.Version != m.Downstream.Version || !reflect.DeepEqual(r.Downstream.Previous, cloneDownstreamPrevious(m.Downstream.Previous)) ||
		!reflect.DeepEqual(r.CaseCounts, m.CaseCounts) || !reflect.DeepEqual(r.CaseCounts, CountGoldenCases(data.cases)) || !matchesEvaluatedCases(r.Cases, data.cases) {
		return false
	}
	hashes := map[string]string{"build": RecipeSHA256(m.Recipe), "evaluate": RecipeSHA256(stepRecipe("evaluate"))}
	for name, step := range data.steps {
		hashes[name] = RecipeSHA256(step.Recipe)
	}
	return reflect.DeepEqual(r.RecipeHashes, hashes)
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
		if c.Adjudication != "accepted" {
			continue
		}
		for _, set := range []string{"public", "licensed"} {
			results, exists := row.CaseSets[set]
			if exists != caseSetMember(row, set) || exists && !reflect.DeepEqual(results, row.Results[callerFor(set)]) {
				return false
			}
		}
	}
	return true
}
