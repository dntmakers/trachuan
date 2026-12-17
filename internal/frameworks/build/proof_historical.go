//go:build frameworksproof

package build

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"reflect"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type ProofRecordedInfo struct {
	RecipeVersion  int
	DumpSHA256     string
	DumpSize       int64
	BuildSHA256    string
	ReportSHA256   string
	IdentitySHA256 string
	GoldenSHA256   string
	Dense          json.RawMessage
	IdentityBytes  []byte
}

func ValidateProofActiveRun(rel string, buildBytes, reportBytes, identityBytes, goldenBytes []byte, dumpSHA string, dumpSize int64, signedDense json.RawMessage) error {
	m, dense, err := decodeProofBuild(buildBytes)
	if err != nil {
		return err
	}
	if m.Recipe.Version != 2 || m.Dump.SHA256 != dumpSHA || m.Dump.Size != dumpSize || m.Downstream.IdentitySHA256 != digest(identityBytes) {
		return proofFailure("binding", fmt.Errorf("active build binding mismatch"))
	}
	if !equalJSON(dense, signedDense) {
		return proofFailure("runtime", fmt.Errorf("active build dense recipe mismatch"))
	}
	if _, err = goldenColumns(csv.NewReader(bytes.NewReader(goldenBytes))); err != nil {
		return proofFailure("binding", err)
	}
	if _, _, err = parsePreviousReport(reportBytes, ""); err != nil {
		return proofFailure("binding", err)
	}
	var report EvaluationReport
	if json.Unmarshal(reportBytes, &report) != nil || !exactjson.MatchesJSON(reportBytes, report) {
		return proofFailure("binding", fmt.Errorf("active evaluation report invalid"))
	}
	if report.Version != 1 || report.Release != rel || !report.Restored || !report.QualityPass || !qualityPass(report) {
		return proofFailure("binding", fmt.Errorf("active evaluation verdict invalid"))
	}
	if report.DumpSHA256 != dumpSHA || report.BuildManifestSHA256 != digest(buildBytes) || report.CaseFileSHA256 != digest(goldenBytes) {
		return proofFailure("binding", fmt.Errorf("active report digest mismatch"))
	}
	if report.CalibrationSHA256 != m.CalibrationSHA256 || report.RecipeHashes["build"] != RecipeSHA256(m.Recipe) ||
		!reflect.DeepEqual(report.CaseCounts, m.CaseCounts) || report.RetrievalRecipeStatus != m.RetrievalRecipe["status"] ||
		report.Downstream.Version != downstream.FormatVersion || report.Downstream.IdentitySHA256 != digest(identityBytes) || !report.Downstream.Pass {
		return proofFailure("binding", fmt.Errorf("active report build mismatch"))
	}
	id, err := downstream.ReadIdentity(bytes.NewReader(identityBytes))
	if err != nil || id.Header.Rel != rel {
		return proofFailure("binding", fmt.Errorf("active identity mismatch"))
	}
	return nil
}

func ReadProofRecordedRun(ctx context.Context, base, rel string, options RunOptions, manifests map[string][]byte) (ProofRecordedInfo, error) {
	if err := ctx.Err(); err != nil {
		return ProofRecordedInfo{}, err
	}
	checked, err := checkedDir(base)
	if err != nil {
		return ProofRecordedInfo{}, err
	}
	if checked != base {
		return ProofRecordedInfo{}, unsafePathError{fmt.Errorf("release directory is not its real path")}
	}
	table := options.ParserTable
	if table == nil {
		table = parse.Default()
	}
	table = table.Clone()
	if err = table.Validate(); err != nil {
		return ProofRecordedInfo{}, proofFailure("binding", err)
	}
	options.ParserTable = table
	snapRaw, ok := manifests["snapshot"]
	if !ok {
		return ProofRecordedInfo{}, proofFailure("binding", fmt.Errorf("recorded snapshot manifest missing"))
	}
	frozen, err := readSnapshotWithManifest(base, table, snapRaw)
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	if _, bound := frozen.outputs[runModeFile]; bound {
		return ProofRecordedInfo{}, proofFailure("binding", fmt.Errorf("recorded run cannot bind proof or trial mode"))
	}
	validation := *frozen
	validation.files = map[string][]byte{}
	validation.hashes = map[string]string{}
	validation.loaded = map[string]bool{}
	snapInputs, err := snapshotInputsFrozen(&validation)
	if err == nil {
		err = validateExistingSnapshot(ctx, &validation, stepRecipe("snapshot"), snapInputs, options)
	}
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	frozen.ocr = options.OCRCapture
	state := frozen.artifactState()
	state.parserTable = table
	if _, err = state.captureBytes(base, "snapshot", snapRaw); err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	for _, step := range []string{"parse", "relate", "chunk", "embed", "build", "evaluate"} {
		raw, present := manifests[step]
		if !present {
			return ProofRecordedInfo{}, proofFailure("binding", fmt.Errorf("recorded %s manifest missing", step))
		}
		if _, err = state.captureBytes(base, step, raw); err != nil {
			return ProofRecordedInfo{}, proofRecordedFailure(err)
		}
	}
	parseStep, err := state.capture(base, "parse")
	if err != nil || !steprecipe.ValidPair(frozen.manifest.Recipe.Version, parseStep.manifest.Recipe.Version) {
		return ProofRecordedInfo{}, proofFailure("binding", fmt.Errorf("recorded snapshot and parse recipes incompatible"))
	}
	for _, step := range []string{"parse", "relate", "chunk", "embed", "build", "evaluate"} {
		expectedInputs, inputErr := stepInputs(base, step, &frozen.manifestHash, state)
		if inputErr != nil {
			return ProofRecordedInfo{}, proofRecordedFailure(inputErr)
		}
		switch step {
		case "relate":
			err = validateExistingRelate(ctx, frozen, base, expectedInputs)
		case "build":
			expectedBuild, buildErr := storedBuildRecipe(base, frozen)
			if buildErr != nil || expectedBuild.Version != 2 {
				return ProofRecordedInfo{}, proofFailure("binding", fmt.Errorf("recorded build recipe mismatch"))
			}
			err = state.validateStep(base, "build", expectedBuild, expectedInputs)
		case "evaluate":
			err = state.validateStep(base, "evaluate", stepRecipe("evaluate"), expectedInputs)
		default:
			captured, capErr := state.capture(base, step)
			if capErr != nil {
				return ProofRecordedInfo{}, proofRecordedFailure(capErr)
			}
			err = state.validateStep(base, step, captured.manifest.Recipe, expectedInputs)
		}
		if err != nil {
			return ProofRecordedInfo{}, proofRecordedFailure(err)
		}
	}
	if err = validateStoredEvaluation(ctx, base, rel, frozen); err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	expectedBuild, err := storedBuildRecipe(base, frozen)
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	vb, err := validatedBuildManifest(base, frozen, expectedBuild)
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	_, dense, err := decodeProofBuild(vb.raw)
	if err != nil {
		return ProofRecordedInfo{}, err
	}
	reportRaw, err := state.read(base, "evaluate", "report.json")
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	return ProofRecordedInfo{
		RecipeVersion:  vb.manifest.Recipe.Version,
		DumpSHA256:     vb.manifest.Dump.SHA256,
		DumpSize:       vb.manifest.Dump.Size,
		BuildSHA256:    digest(vb.raw),
		ReportSHA256:   digest(reportRaw),
		IdentitySHA256: vb.manifest.Downstream.IdentitySHA256,
		GoldenSHA256:   frozen.outputs["trachuan/golden.csv"],
		Dense:          dense,
		IdentityBytes:  vb.identityBytes,
	}, nil
}

func decodeProofBuild(raw []byte) (buildManifest, json.RawMessage, error) {
	m, err := decodeBuildManifest(raw)
	if err != nil {
		return buildManifest{}, nil, proofFailure("binding", err)
	}
	dense, err := json.Marshal(m.Recipe.Parameters["dense_recipe"])
	if err != nil {
		return buildManifest{}, nil, proofFailure("runtime", err)
	}
	if _, err = steprecipe.DecodeDense(dense); err != nil {
		return buildManifest{}, nil, proofFailure("runtime", err)
	}
	canonical, err := exactjson.CanonicalJSON(dense)
	if err != nil {
		return buildManifest{}, nil, proofFailure("runtime", err)
	}
	return m, canonical, nil
}

func proofRecordedFailure(err error) error {
	if ProofFailureCode(err) == "unsafe_path" {
		return err
	}
	return proofFailure("binding", err)
}

func proofLawReleases(releases *[]lawRelease) (json.RawMessage, error) {
	value := []lawRelease{}
	if releases != nil {
		value = *releases
	}
	canonical, err := canonicalValue(value)
	if err != nil {
		return nil, proofFailure("internal", err)
	}
	return canonical, nil
}

func canonicalValue(value any) (json.RawMessage, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return exactjson.CanonicalJSON(raw)
}

func withoutRunMode(m manifest) manifest {
	inputs := make(map[string]*string, len(m.Inputs))
	for key, value := range m.Inputs {
		if key != runModeFile {
			inputs[key] = value
		}
	}
	outputs := make(map[string]string, len(m.Outputs))
	for key, value := range m.Outputs {
		if key != runModeFile {
			outputs[key] = value
		}
	}
	m.Inputs, m.Outputs = inputs, outputs
	return m
}

func proofSnapshotFailure(err error) error {
	if ProofFailureCode(err) == "unsafe_path" {
		return err
	}
	return proofFailure("input_changed", err)
}
