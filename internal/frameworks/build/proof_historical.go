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
	LexicalRuntime map[string]string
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
	if _, err = validHistoricalLexicalRuntime(m.Recipe.Parameters["lexical_runtime"]); err != nil {
		return proofFailure("binding", err)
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
	baseDir, err := ProofOpenCheckedDir(base)
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	_ = baseDir.Close()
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
	frozen, err := loadCustodySnapshot(base, table, snapRaw, false, options.OCRCapture)
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	if _, bound := frozen.outputs[runModeFile]; bound {
		return ProofRecordedInfo{}, proofFailure("binding", fmt.Errorf("recorded run cannot bind proof or trial mode"))
	}
	validation := cloneSnapshotInputs(frozen)
	snapInputs, err := snapshotInputsFrozen(validation)
	if err == nil {
		err = validateExistingSnapshot(ctx, validation, stepRecipe("snapshot"), snapInputs, options)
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
	var buildSizes map[string]int64
	for _, step := range []string{"parse", "relate", "chunk", "embed", "build", "evaluate"} {
		raw, present := manifests[step]
		if !present {
			return ProofRecordedInfo{}, proofFailure("binding", fmt.Errorf("recorded %s manifest missing", step))
		}
		sizes, loadErr := loadCustodyStep(base, step, state, raw)
		if loadErr != nil {
			return ProofRecordedInfo{}, proofRecordedFailure(loadErr)
		}
		if step == "build" {
			buildSizes = sizes
		}
	}
	parseStep, err := state.capture(base, "parse")
	if err != nil || !steprecipe.ValidPair(frozen.manifest.Recipe.Version, parseStep.manifest.Recipe.Version) {
		return ProofRecordedInfo{}, proofFailure("binding", fmt.Errorf("recorded snapshot and parse recipes incompatible"))
	}
	expectedBuild, lexRuntime, err := historicalBuildRecipe(base, frozen)
	if err != nil {
		return ProofRecordedInfo{}, proofFailure("binding", err)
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
			err = state.capturePublished(base, "build", expectedBuild, expectedInputs)
		case "evaluate":
			err = state.capturePublished(base, "evaluate", stepRecipe("evaluate"), expectedInputs)
		default:
			captured, capErr := state.capture(base, step)
			if capErr != nil {
				return ProofRecordedInfo{}, proofRecordedFailure(capErr)
			}
			err = state.capturePublished(base, step, captured.manifest.Recipe, expectedInputs)
		}
		if err != nil {
			return ProofRecordedInfo{}, proofRecordedFailure(err)
		}
	}
	vb, reportRaw, err := validateHistoricalEvaluation(ctx, base, rel, frozen, expectedBuild, buildSizes["frameworks.dump"])
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	_, dense, err := decodeProofBuild(vb.raw)
	if err != nil {
		return ProofRecordedInfo{}, err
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
		LexicalRuntime: lexRuntime,
		IdentityBytes:  vb.identityBytes,
	}, nil
}

func validateHistoricalEvaluation(ctx context.Context, base, rel string, frozen *snapshotParseInputs, expected recipe, dumpSize int64) (validatedBuild, []byte, error) {
	state := frozen.artifactState()
	vb, err := validateHistoricalBuild(base, frozen, expected, dumpSize)
	if err != nil {
		return validatedBuild{}, nil, err
	}
	data, err := readDatabaseInputsContext(ctx, base, frozen, expected)
	if err != nil {
		return validatedBuild{}, nil, err
	}
	raw, err := state.read(base, "evaluate", "report.json")
	if err != nil {
		return validatedBuild{}, nil, err
	}
	var report EvaluationReport
	if json.Unmarshal(raw, &report) != nil || !exactjson.MatchesJSON(raw, report) {
		return validatedBuild{}, nil, fmt.Errorf("evaluation report mismatch")
	}
	if err = bindReport(frozen, report, rel, vb, data); err != nil {
		return validatedBuild{}, nil, err
	}
	for _, name := range []string{downstreamIdentityOutput, downstreamChangesOutput} {
		a, hashErr := state.hash(base, "build", name)
		if hashErr != nil {
			return validatedBuild{}, nil, hashErr
		}
		b, hashErr := state.hash(base, "evaluate", name)
		if hashErr != nil || a != b {
			return validatedBuild{}, nil, fmt.Errorf("evaluation downstream artifact mismatch")
		}
	}
	reference, prev, err := readPreviousReportFrozen(frozen, rel)
	if err != nil {
		return validatedBuild{}, nil, err
	}
	if !reflect.DeepEqual(reference, report.Previous) {
		return validatedBuild{}, nil, fmt.Errorf("evaluation previous report mismatch")
	}
	stored := report.PreviousDiff
	compareRelease(frozen, prev, &report, data.cases, false)
	if !reflect.DeepEqual(stored, report.PreviousDiff) {
		return validatedBuild{}, nil, fmt.Errorf("evaluation comparison mismatch")
	}
	if report.QualityPass != qualityPass(report) {
		return validatedBuild{}, nil, fmt.Errorf("evaluation verdict mismatch")
	}
	return vb, raw, nil
}

func decodeProofBuild(raw []byte) (buildManifest, json.RawMessage, error) {
	m, _, err := decodeHistoricalBuildManifest(raw)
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
