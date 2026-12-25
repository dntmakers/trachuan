//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const (
	activeRel       = "20990101"
	twoRel          = "20990102"
	eightRel        = "20990103"
	goldenCSVHeader = "id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\n"
)

var fixtureCodes = []string{"fw-a", "fw-b", "fw-c", "fw-d", "fw-e", "fw-f", "fw-g", "fw-h", "fw-i", "fw-j"}

type freezeFixture struct {
	root, work, source string
	env                Env
	pools              []Pool
	signed             releaseverify.Manifest
	pairManifest       []byte
	report             []byte
	activeIdentity     []byte
	golden             []byte
}

func poolCodes(name string) []string {
	switch name {
	case "base":
		return fixtureCodes[:1]
	case "two":
		return fixtureCodes[:3]
	case "eight":
		return fixtureCodes[:9]
	}
	return fixtureCodes
}

func newFreezeFixture(t *testing.T) *freezeFixture {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	f := &freezeFixture{root: root, work: filepath.Join(root, "work"), source: filepath.Join(root, "source")}
	t.Chdir(root)
	t.Setenv("TMPDIR", root)
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("FRAMEWORKS_SOURCE_DIR", f.source)
	t.Setenv("FRAMEWORKS_WORK_DIR", f.work)
	for _, dir := range []string{"home", "sources", "source/trachuan", "work/proof/" + testID + "/input", "bin"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, dir), 0o700))
	}
	require.NoError(t, os.Chmod(root, 0o700))
	for _, code := range fixtureCodes {
		writePrivate(t, filepath.Join(f.source, code+".json"), catalog(code))
	}
	f.golden = []byte(goldenCSVHeader +
		"c1,invented positive,fw-a,v1,A-2,false,false,,accepted,\n" +
		"c2,invented negative,absent,,,true,false,,accepted,\n")
	writePrivate(t, filepath.Join(f.source, "trachuan", "golden.csv"), f.golden)
	writePrivate(t, filepath.Join(f.source, "trachuan", "golden-review.yaml"), []byte(goldenReviewYAML(sum(f.golden))))
	bootstrapReportSHA := strings.Repeat("1", 64)
	writePrivate(t, filepath.Join(root, "sources", "frameworks-floors.yaml"), []byte(floorsYAML("20981231", bootstrapReportSHA, 50)))
	writePrivate(t, filepath.Join(f.source, "trachuan", "floors.yaml"), []byte(floorsYAML("20981231", bootstrapReportSHA, 60)))
	dump, buildJSON, report, identity := f.buildOriginal(t, activeRel, poolCodes("base"), true)
	f.report = report
	f.activeIdentity = identity
	writePrivate(t, filepath.Join(f.source, "trachuan", "previous-report.json"), f.report)
	writePrivate(t, filepath.Join(f.source, "trachuan", "previous-identity.jsonl"), f.activeIdentity)
	writePrivate(t, filepath.Join(root, "sources", "frameworks-floors.yaml"), []byte(floorsYAML(activeRel, sum(f.report), 50)))
	writePrivate(t, filepath.Join(f.source, "trachuan", "floors.yaml"), []byte(floorsYAML(activeRel, sum(f.report), 60)))
	f.pairManifest = []byte(`{"invented":"manifest"}`)
	writePrivate(t, filepath.Join(f.work, "release-inputs", "frameworks-"+activeRel, "manifest.json"), f.pairManifest)
	writePrivate(t, filepath.Join(f.work, "release-inputs", "frameworks-"+activeRel, "manifest.sigstore.json"), []byte(`{"invented":"bundle"}`))
	f.signed = signedManifest(t, f.report, f.activeIdentity, dump, buildJSON)
	f.env = Env{
		Config: fixtureConfig(t), Work: f.work, ID: testID, Executable: filepath.Join(root, "bin", "corpus"),
		Table: parse.Default(), OCRCapture: ocr.CaptureService{}, Verify: f.verify,
		Fixtures: fstest.MapFS{"growth.json": {Data: []byte(`{"invented":true}`)}},
	}
	writePrivate(t, f.env.Executable, []byte("invented executable"))
	f.buildOriginal(t, twoRel, poolCodes("two"), false)
	f.buildOriginal(t, eightRel, poolCodes("eight"), false)
	rel := 20990111
	for _, name := range []string{"base", "two", "eight"} {
		pool := Pool{Name: name, Baseline: fmt.Sprint(rel), Trial: fmt.Sprint(rel + 1)}
		f.snapshot(t, pool.Baseline, poolCodes(name), false)
		f.snapshot(t, pool.Trial, poolCodes(name), true)
		f.pools = append(f.pools, pool)
		rel += 2
	}
	f.stage(t, "baseline.json", fmt.Sprintf(`{"active":{"manifest_sha256":"%s","rel":"%s","sequence":7},"recorded":{"eight":"%s","two":"%s"}}`, sum(f.pairManifest), activeRel, eightRel, twoRel))
	f.stage(t, "free.json", `{"invented":"free"}`)
	f.stage(t, "holdout.json", `{"invented":"holdout-not-json-decoded"}`)
	return f
}

func (f *freezeFixture) verify(_ context.Context, kind releaseverify.Kind, country, rel string, manifest, bundle []byte) (*releaseverify.Result, error) {
	if kind != releaseverify.Frameworks || country != "" || rel != activeRel {
		return nil, errors.New("unexpected verification")
	}
	return &releaseverify.Result{Manifest: f.signed, ManifestBytes: bytes.Clone(manifest), BundleBytes: bytes.Clone(bundle), SHA256: sum(manifest)}, nil
}

func (f *freezeFixture) snapshot(t *testing.T, rel string, codes []string, trial bool) {
	t.Helper()
	writePrivate(t, filepath.Join(f.root, "sources", "frameworks.yaml"), registryYAML(codes))
	options := build.RunOptions{Config: fixtureConfig(t), ParserTable: parse.Default(), PDFRuntime: build.NewLazyPDFRuntime(t.Context()), OCRCapture: ocr.CaptureService{}, TrialRetrieval4: trial}
	err := build.ProofSnapshot(t.Context(), rel, options.WithPairVerifier(f.verify))
	require.NoError(t, err, "%v", errors.Unwrap(err))
}

func (f *freezeFixture) buildOriginal(t *testing.T, rel string, codes []string, bootstrap bool) (dump, buildJSON, report, identity []byte) {
	t.Helper()
	_ = os.RemoveAll(filepath.Join(f.work, rel))
	writePrivate(t, filepath.Join(f.root, "sources", "frameworks.yaml"), registryYAML(codes))
	opts := build.RunOptions{Config: fixtureConfig(t), ParserTable: parse.Default(), PDFRuntime: build.NewLazyPDFRuntime(t.Context()), OCRCapture: ocr.CaptureService{}}
	if !bootstrap {
		opts = opts.WithPairVerifier(f.verify)
	}
	_ = build.RunWithOptions(t.Context(), rel, io.Discard, syntheticEmbedder{}, stopAtBuildDB{}, opts)
	base := filepath.Join(f.work, rel)
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
		require.FileExists(t, filepath.Join(base, step, "manifest.json"))
	}
	controls := readJSONL[build.Control](t, filepath.Join(base, "parse", "controls.jsonl"))
	regRaw, err := os.ReadFile(filepath.Join(base, "snapshot", "sources", "frameworks.yaml"))
	require.NoError(t, err)
	reg, err := parseRegistry(regRaw)
	require.NoError(t, err)
	cases, err := build.MapGoldenCases(bytes.NewReader(f.golden), reg, controls)
	require.NoError(t, err)
	caseHash := sum(f.golden)
	buildDir := filepath.Join(base, "build")
	casesRaw := encodeJSONL(t, cases)
	writePrivate(t, filepath.Join(buildDir, "cases.jsonl"), casesRaw)
	buildRecipe := canonicalBuildRecipe2(t)
	draftRaw, err := json.Marshal(buildRecipe["parameters"].(map[string]any)["retrieval_recipe"])
	require.NoError(t, err)
	draft, err := steprecipe.DecodeRetrieval(draftRaw)
	require.NoError(t, err)
	calHash := steprecipe.CalibrationHash(draft, steprecipe.Dense(), lexical.Recipe1())
	calRec, err := build.CalibrateCases(t.Context(), syntheticCalEngine{hash: calHash}, cases, caseHash)
	require.NoError(t, err)
	calRaw, err := json.Marshal(calRec)
	require.NoError(t, err)
	calRaw = append(calRaw, '\n')
	calSHA := sum(calRaw)
	writePrivate(t, filepath.Join(buildDir, "calibration.json"), calRaw)
	dump = []byte("invented dump " + rel)
	writePrivate(t, filepath.Join(buildDir, "frameworks.dump"), dump)
	idModel := identityModel(rel, codes, controls)
	var idBuf bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&idBuf, idModel))
	identity = idBuf.Bytes()
	writePrivate(t, filepath.Join(buildDir, "identity.jsonl"), identity)
	var prevID *downstream.Identity
	var prevDown any
	if !bootstrap {
		parsedPrev, parseErr := downstream.ReadIdentity(bytes.NewReader(f.activeIdentity))
		require.NoError(t, parseErr)
		prevID = &parsedPrev
		prevDown = map[string]any{"rel": activeRel, "manifest_sha256": sum(f.pairManifest), "identity_sha256": sum(f.activeIdentity)}
	}
	chModel, err := downstream.Compare(prevID, idModel)
	require.NoError(t, err)
	var chBuf bytes.Buffer
	require.NoError(t, downstream.WriteChanges(&chBuf, chModel))
	changes := chBuf.Bytes()
	writePrivate(t, filepath.Join(buildDir, "changes.jsonl"), changes)
	measured := measuredRetrieval2(calRec.Threshold, calSHA)
	buildJSON, err = json.Marshal(map[string]any{
		"dump":               map[string]any{"sha256": sum(dump), "size": len(dump)},
		"recipe":             buildRecipe,
		"retrieval_recipe":   measured,
		"calibration_sha256": calSHA,
		"case_counts":        build.CountGoldenCases(cases),
		"downstream": map[string]any{
			"version":         downstream.FormatVersion,
			"identity_sha256": sum(identity),
			"changes_sha256":  sum(changes),
			"previous":        prevDown,
		},
	})
	require.NoError(t, err)
	buildJSON = append(buildJSON, '\n')
	writePrivate(t, filepath.Join(buildDir, "build.json"), buildJSON)
	stepHashes := map[string]string{}
	recipeHashes := map[string]string{"build": build.RecipeSHA256(buildRecipe), "evaluate": build.RecipeSHA256(evalStepRecipe())}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		stepHashes[step] = sum(raw)
		var m map[string]any
		require.NoError(t, json.Unmarshal(raw, &m))
		recipeHashes[step] = build.RecipeSHA256(m["recipe"])
	}
	buildManifestRaw, err := json.Marshal(map[string]any{
		"recipe": buildRecipe,
		"inputs": map[string]string{
			"snapshot/manifest.json": stepHashes["snapshot"],
			"parse/manifest.json":    stepHashes["parse"],
			"relate/manifest.json":   stepHashes["relate"],
			"chunk/manifest.json":    stepHashes["chunk"],
			"embed/manifest.json":    stepHashes["embed"],
		},
		"outputs": map[string]string{
			"build.json":       sum(buildJSON),
			"calibration.json": calSHA,
			"cases.jsonl":      sum(casesRaw),
			"changes.jsonl":    sum(changes),
			"frameworks.dump":  sum(dump),
			"identity.jsonl":   sum(identity),
		},
	})
	require.NoError(t, err)
	buildManifestRaw = append(buildManifestRaw, '\n')
	writePrivate(t, filepath.Join(buildDir, "manifest.json"), buildManifestRaw)
	evalDir := filepath.Join(base, "evaluate")
	writePrivate(t, filepath.Join(evalDir, "identity.jsonl"), identity)
	writePrivate(t, filepath.Join(evalDir, "changes.jsonl"), changes)
	report = buildReportBytes(t, rel, codes, cases, dump, buildJSON, identity, changes, prevDown, caseHash, calSHA, calRec.Threshold, recipeHashes, bootstrap, f)
	writePrivate(t, filepath.Join(evalDir, "report.json"), report)
	evalManifestRaw, err := json.Marshal(map[string]any{
		"recipe": evalStepRecipe(),
		"inputs": map[string]string{
			"snapshot/manifest.json": stepHashes["snapshot"],
			"parse/manifest.json":    stepHashes["parse"],
			"relate/manifest.json":   stepHashes["relate"],
			"chunk/manifest.json":    stepHashes["chunk"],
			"embed/manifest.json":    stepHashes["embed"],
			"build/manifest.json":    sum(buildManifestRaw),
		},
		"outputs": map[string]string{
			"changes.jsonl":  sum(changes),
			"identity.jsonl": sum(identity),
			"report.json":    sum(report),
		},
	})
	require.NoError(t, err)
	evalManifestRaw = append(evalManifestRaw, '\n')
	writePrivate(t, filepath.Join(evalDir, "manifest.json"), evalManifestRaw)
	return dump, buildJSON, report, identity
}

func (f *freezeFixture) stage(t *testing.T, name, data string) {
	t.Helper()
	writePrivate(t, filepath.Join(f.work, "proof", testID, "input", name), []byte(data))
}

func (f *freezeFixture) freeze(t *testing.T) *Frozen {
	t.Helper()
	frozen, err := Freeze(t.Context(), f.env, f.pools)
	require.NoError(t, err)
	return frozen
}

func signedManifest(t *testing.T, report, identity, dump, buildJSON []byte) releaseverify.Manifest {
	t.Helper()
	raw, err := json.Marshal(steprecipe.Dense())
	require.NoError(t, err)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var dense map[string]any
	require.NoError(t, decoder.Decode(&dense))
	var built struct {
		RetrievalRecipe json.RawMessage `json:"retrieval_recipe"`
	}
	require.NoError(t, json.Unmarshal(buildJSON, &built))
	decoder = json.NewDecoder(bytes.NewReader(built.RetrievalRecipe))
	decoder.UseNumber()
	var retrieval map[string]any
	require.NoError(t, decoder.Decode(&retrieval))
	return releaseverify.Manifest{
		"rel": activeRel, "sequence": json.Number("7"), "build_artifact_sha256": sum(buildJSON),
		"report":     map[string]any{"sha256": sum(report), "quality_pass": true},
		"dump":       map[string]any{"object": "frameworks/" + activeRel + "/frameworks.dump", "sha256": sum(dump), "size": json.Number(fmt.Sprint(len(dump)))},
		"downstream": map[string]any{"version": json.Number("1"), "identity_sha256": sum(identity), "changes_sha256": strings.Repeat("0", 64)},
		"recipes":    map[string]any{"dense": dense, "retrieval": retrieval},
	}
}

func catalog(code string) []byte {
	return []byte(`{"catalog":{"groups":[{"id":"a","title":"invented ` + code + `","controls":[{"id":"a-2","title":"invented control ` + code + `","parts":[{"prose":"invented body ` + code + `"}]}]}]}}`)
}

func goldenReviewYAML(hash string) string {
	return fmt.Sprintf("reviews:\n  - release: '%s'\n    reviewer: coordinator\n    date: '2099-01-01'\n    csv_sha256: %s\n    added: []\n    rejected: []\n    retargeted: []\n    note: invented review\n", activeRel, hash)
}

func floorsYAML(rel, reportSHA string, pct int) string {
	return fmt.Sprintf("baselines:\n  - release: '%s'\n    report_sha256: %s\n    reviewer: coordinator\n    date: '2099-01-01'\n    lower_floor_reason: ''\n    floors:\n      open:\n        recall_at_8: %d\n        mrr_at_8: %d\n      filtered:\n        recall_at_8: %d\n        mrr_at_8: %d\n      abstention_balanced_accuracy: %d\n", rel, reportSHA, pct, pct, pct, pct, pct)
}

func registryYAML(codes []string) []byte {
	var out strings.Builder
	out.WriteString("frameworks:\n")
	for i, code := range codes {
		data := catalog(code)
		//nolint:misspell // Registry fields follow the design.
		fmt.Fprintf(&out, "  - code: %s\n    version: v1\n    name: Invented %s\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: cc0\n    licence_url: https://example.invalid/license\n    ordinal: %d\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 2\n    files:\n      - path: %s.json\n        sha256: %s\n        size: %d\n        role: catalog\n        format: oscal-json\n", code, code, i+1, code, sum(data), len(data))
	}
	return []byte(out.String())
}

func writePrivate(t *testing.T, path string, data []byte) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, data, 0o600))
}

func sum(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

type syntheticEmbedder struct{}

func (syntheticEmbedder) Recipe() string {
	return embedding.StageRecipeHash(embedding.DocumentRecipe1())
}
func (syntheticEmbedder) Check(context.Context) error { return nil }
func (syntheticEmbedder) Validate(context.Context, build.EmbedArtifact, string, []build.Chunk, string) error {
	return nil
}
func (syntheticEmbedder) Build(_ context.Context, _ string, chunks []build.Chunk, _ string) (build.EmbedResult, error) {
	return build.EmbedResult{Index: json.RawMessage(`{"rows":1}`), Vectors: []byte("v"), Rows: len(chunks)}, nil
}
func (syntheticEmbedder) Read(context.Context, build.EmbedArtifact, string, []build.Chunk, string) ([]build.Vector, error) {
	return nil, nil
}

type stopAtBuildDB struct{}

func (stopAtBuildDB) Build(context.Context, build.DatabaseRequest, func(context.Context, *pgx.Conn) error) error {
	return errors.New("stop at build")
}

type syntheticCalEngine struct{ hash string }

func (e syntheticCalEngine) CalibrationRecipeHash() string { return e.hash }
func (syntheticCalEngine) CalibrationSearch(_ context.Context, q string) (*float64, bool, error) {
	score := 0.8
	if strings.Contains(q, "negative") {
		score = 0.2
	}
	return &score, false, nil
}

func fixtureConfig(t *testing.T) build.Config {
	t.Helper()
	cfg, err := build.ConfigFromEnv()
	require.NoError(t, err)
	return cfg
}
