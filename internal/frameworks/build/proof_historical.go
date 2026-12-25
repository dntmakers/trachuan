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
	Cases          []GoldenCase
	Report         EvaluationReport
	ReportRaw      []byte
	Golden         []byte

	Controls        []Control
	RetrievalRecipe json.RawMessage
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
	if err = checkRecordedPair(manifests["build"]); err != nil {
		return ProofRecordedInfo{}, err
	}
	if options.ParserTable, err = options.proofParserTable(); err != nil {
		return ProofRecordedInfo{}, proofFailure("binding", err)
	}
	frozen, sizes, err := loadProofSteps(ctx, base, options, manifests)
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	expectedBuild, lexRuntime, err := historicalBuildRecipe(base, frozen)
	if err != nil {
		return ProofRecordedInfo{}, proofFailure("binding", err)
	}
	if err = checkProofSteps(ctx, base, frozen, expectedBuild); err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	stored, err := validateHistoricalEvaluation(ctx, base, rel, frozen, expectedBuild, sizes["build"]["frameworks.dump"])
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	vb := stored.build
	_, dense, err := decodeProofBuild(vb.raw)
	if err != nil {
		return ProofRecordedInfo{}, err
	}
	retrieval, err := canonicalValue(vb.manifest.RetrievalRecipe)
	if err != nil {
		return ProofRecordedInfo{}, proofFailure("binding", err)
	}
	golden, err := frozen.read("trachuan/golden.csv", true)
	if err != nil {
		return ProofRecordedInfo{}, proofRecordedFailure(err)
	}
	return ProofRecordedInfo{
		RecipeVersion:  vb.manifest.Recipe.Version,
		DumpSHA256:     vb.manifest.Dump.SHA256,
		DumpSize:       vb.manifest.Dump.Size,
		BuildSHA256:    digest(vb.raw),
		ReportSHA256:   digest(stored.raw),
		IdentitySHA256: vb.manifest.Downstream.IdentitySHA256,
		GoldenSHA256:   frozen.outputs["trachuan/golden.csv"],
		Dense:          dense,
		LexicalRuntime: lexRuntime,
		IdentityBytes:  vb.identityBytes,
		Cases:          stored.data.cases,
		Report:         stored.report,
		ReportRaw:      stored.raw,
		Golden:         golden,

		Controls:        stored.data.controls,
		RetrievalRecipe: retrieval,
	}, nil
}

func validateHistoricalEvaluation(ctx context.Context, base, rel string, frozen *snapshotParseInputs, expected recipe, dumpSize int64) (storedEvaluation, error) {
	state := frozen.artifactState()
	vb, err := validateHistoricalBuild(base, frozen, expected, dumpSize)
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
	stored := report.PreviousDiff
	compareRelease(frozen, prev, &report, data.cases, false)
	if !reflect.DeepEqual(stored, report.PreviousDiff) {
		return storedEvaluation{}, fmt.Errorf("evaluation comparison mismatch")
	}
	if report.QualityPass != qualityPass(report) {
		return storedEvaluation{}, fmt.Errorf("evaluation verdict mismatch")
	}
	return storedEvaluation{build: vb, data: data, report: report, raw: raw}, nil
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
	pair, err := ProofDumpPair(dense)
	if err != nil {
		return buildManifest{}, nil, err
	}
	return m, pair, nil
}

func proofRecordedFailure(err error) error {
	if ProofFailureCode(err) == "unsafe_path" {
		return err
	}
	return proofFailure("binding", err)
}
