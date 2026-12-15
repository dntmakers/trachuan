package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
)

type EvaluationReport struct {
	Version             int               `json:"version"`
	Release             string            `json:"rel"`
	DumpSHA256          string            `json:"dump_sha256"`
	BuildManifestSHA256 string            `json:"build_manifest_sha256"`
	RecipeHashes        map[string]string `json:"recipe_hashes"`
	CaseFileSHA256      string            `json:"case_file_sha256"`
	ReviewSHA256        string            `json:"review_sha256"`
	CaseCounts          []GoldenCaseCount `json:"case_counts"`
	CalibrationSHA256   string            `json:"calibration_sha256"`
	Threshold           *float64          `json:"threshold"`
	Noise               string            `json:"noise"`
	EvaluationResult
	RestoredEdges RestoredEdgesResult    `json:"restored_edges"`
	Downstream    DownstreamCheckResult  `json:"downstream"`
	Floors        map[string]FloorResult `json:"floors"`
	Previous      *previousReference     `json:"previous"`
	PreviousDiff  previousComparison     `json:"previous_diff"`
	QualityPass   bool                   `json:"quality_pass"`
}

func optionalArtifact(path string) ([]byte, error) {
	raw, err := readFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}
func RecipeSHA256(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	var normalized any
	if json.Unmarshal(raw, &normalized) != nil {
		return ""
	}
	raw, _ = json.Marshal(normalized)
	return digest(raw)
}

func evaluateStep(ctx context.Context, base, dir string, request DatabaseRequest, database Database, frozen *snapshotParseInputs) error {
	evaluator, ok := database.(Evaluator)
	if !ok {
		return fmt.Errorf("database evaluator unavailable")
	}
	state := frozen.artifactState()
	if _, err := frozen.catalogProvenance(base); err != nil {
		return err
	}
	expected, err := storedBuildRecipe(base, frozen)
	if err != nil {
		return err
	}
	vb, validateErr := validatedBuildManifest(base, frozen, expected)
	if validateErr != nil {
		return validateErr
	}
	built, raw := vb.manifest, vb.raw
	data, err := readDatabaseInputsContext(ctx, base, frozen)
	if err != nil {
		return err
	}
	builtCases, err := readStepRows[GoldenCase](frozen, base, "build", "cases.jsonl")
	if err != nil {
		return err
	}
	if RecipeSHA256(builtCases) != RecipeSHA256(data.cases) {
		return fmt.Errorf("built case mapping mismatch")
	}
	previousIdentity, previousBinding, err := readFrozenPredecessor(frozen)
	if err != nil {
		return err
	}
	buildIDBytes, buildChBytes := vb.identityBytes, vb.changesBytes
	request.DumpPath, err = state.artifactPath(base, "build", "frameworks.dump")
	if err != nil {
		return err
	}
	request.DumpSHA256, err = state.hash(base, "build", "frameworks.dump")
	if err != nil {
		return err
	}
	inspector := resolveRestoredInspector(frozen.inspectRestored)
	var inspected *restoredInspection
	req := EvaluationRequest{
		DatabaseRequest:   request,
		Cases:             data.cases,
		CaseFileSHA256:    data.caseHash,
		Controls:          data.controls,
		CalibrationSHA256: built.CalibrationSHA256,
		RecipeHashes:      map[string]string{},
		InputHashes:       map[string]string{},
		RetrievalRecipe:   built.RetrievalRecipe,
		InspectRestored: func(ctx context.Context, conn *pgx.Conn) error {
			inspected = nil
			res, inspectErr := inspector(ctx, conn, data, built, buildIDBytes, buildChBytes, previousIdentity, previousBinding, request.Rel)
			if inspectErr != nil {
				return inspectErr
			}
			if !res.edges.Pass {
				return staticEvaluationError("restored edges check failed")
			}
			if !res.downstream.Pass {
				return staticEvaluationError("evaluated downstream check failed")
			}
			inspected = &res
			return nil
		},
	}
	req.Calibration, req.EntitledCalibration = vb.public, vb.entitled
	for name, step := range data.steps {
		req.RecipeHashes[name] = RecipeSHA256(step.Recipe)
		req.InputHashes[name] = step.InputHash
	}
	recipes := map[string]string{}
	for name, hash := range req.RecipeHashes {
		recipes[name] = hash
	}
	recipes["build"] = RecipeSHA256(built.Recipe)
	recipes["evaluate"] = RecipeSHA256(stepRecipe("evaluate"))
	review, err := frozen.read("trachuan/golden-review.yaml", true)
	if err != nil {
		return err
	}
	report := EvaluationReport{Version: 1, Release: request.Rel, DumpSHA256: built.Dump.SHA256, BuildManifestSHA256: digest(raw), RecipeHashes: recipes, CaseFileSHA256: data.caseHash, CaseCounts: CountGoldenCases(data.cases), CalibrationSHA256: built.CalibrationSHA256, Noise: "Small case sets: one case moves recall by several percentage points. Abstention is biased by calibration on the scored public case set.", Floors: map[string]FloorResult{}}
	previous, previousData, previousErr := readPreviousReportFrozen(frozen, request.Rel)
	if previousErr != nil {
		return previousErr
	}
	report.Previous = previous
	if review != nil {
		report.ReviewSHA256 = digest(review)
	}
	if req.Calibration != nil {
		report.Threshold = &req.Calibration.Threshold
	}
	baselineFiles := map[string]string{"public": "sources/frameworks-floors.yaml", "licensed": "trachuan/floors.yaml"}
	baselines := map[string][]floorBaseline{}
	floorHashes := map[string]string{}
	for _, caseSet := range []string{"public", "licensed"} {
		file, fileErr := frozen.read(baselineFiles[caseSet], true)
		if fileErr != nil {
			return fileErr
		}
		if file != nil {
			baselines[caseSet], err = parseFloors(file)
			if err != nil {
				return err
			}
			floorHashes[caseSet] = digest(file)
		}
	}
	result, err := evaluator.Evaluate(ctx, req)
	if err != nil {
		var staticErr *StaticEvaluationError
		if errors.As(err, &staticErr) {
			return staticErr
		}
		return hide("evaluate database", err)
	}
	resultData, encodeErr := json.Marshal(result)
	if encodeErr != nil {
		return hide("encode evaluation result", encodeErr)
	}
	if decodeErr := json.Unmarshal(resultData, &result); decodeErr != nil {
		return hide("decode evaluation result", decodeErr)
	}

	if err := state.verifyExternal(base, "build", "frameworks.dump"); err != nil {
		return err
	}
	if inspected == nil {
		return ErrRestoredNotInspected
	}
	report.EvaluationResult = result
	report.RestoredEdges = inspected.edges
	report.Downstream = inspected.downstream
	for _, caseSet := range []string{"public", "licensed"} {
		report.Floors[caseSet] = checkFloors(baselines[caseSet], floorHashes[caseSet], result.CaseSets[caseSet])
	}
	four := built.Recipe.Version == 4
	if four && !validFourReport(report, request.Rel, vb, data, frozen.outputs["trachuan/golden-review.yaml"]) {
		return fmt.Errorf("evaluation report mismatch")
	}
	if evidence := compareRelease(frozen, previousData, &report, data.cases, four); evidence != nil {
		if err := writeJSON(dir, pairedAbstentionOutput, evidence, frozen.stage); err != nil {
			return err
		}
	}
	report.QualityPass = qualityPass(report)
	if err := writeFile(dir, downstreamIdentityOutput, inspected.identityBytes, frozen.stage); err != nil {
		return err
	}
	if err := writeFile(dir, downstreamChangesOutput, inspected.changesBytes, frozen.stage); err != nil {
		return err
	}
	if err := writeJSON(dir, "report.json", report, frozen.stage); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

func qualityPass(r EvaluationReport) bool {
	if r.Previous == nil {
		if r.PreviousDiff.Status != "not_applicable" {
			return false
		}
	} else if r.PreviousDiff.Status != "evaluated" || !r.PreviousDiff.Pass {
		return false
	}
	if !r.Restored || r.RetrievalRecipeStatus != "measured" || r.CalibrationSHA256 == "" || r.Threshold == nil || !r.Invariant.Pass || !r.RestoredEdges.Pass || !r.Downstream.Pass {
		return false
	}
	for _, g := range r.Gaps {
		if g.Blocks && g.Count > 0 {
			return false
		}
	}
	for _, caseSet := range []string{"public", "licensed"} {
		c, ok := r.CaseSets[caseSet]
		if !ok || !c.Filter.Pass || !r.Floors[caseSet].Pass {
			return false
		}
	}
	return true
}
