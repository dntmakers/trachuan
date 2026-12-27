//go:build integration && frameworksproof

package cli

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
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const (
	pairActiveRel   = "20990101"
	pairBaselineRel = "20990111"
	pairTrialRel    = "20990112"
)

type countingRunDatabase struct {
	proof.RunDatabase
	calls []string
}

func (d *countingRunDatabase) Build(ctx context.Context, req build.DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	d.calls = append(d.calls, "build "+req.Rel)
	return d.RunDatabase.Build(ctx, req, load)
}

func (d *countingRunDatabase) Evaluate(ctx context.Context, req build.EvaluationRequest) (build.EvaluationResult, error) {
	d.calls = append(d.calls, "evaluate "+req.Rel)
	return d.RunDatabase.Evaluate(ctx, req)
}

type pairFixture struct {
	*proofRoundTrip
	root, files string
	env         proof.Env
	signed      releaseverify.Manifest
	locks       *proof.Locks
	documents   build.Embedder
	golden      []byte
}

func pairDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func pairWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, data, 0600))
}

func pairRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func pairCauses(err error) []string {
	if err == nil {
		return nil
	}
	causes := []string{err.Error()}
	switch wrapped := err.(type) { //nolint:errorlint // Walks every branch of the tree.
	case interface{ Unwrap() []error }:
		for _, cause := range wrapped.Unwrap() {
			causes = append(causes, pairCauses(cause)...)
		}
	case interface{ Unwrap() error }:
		causes = append(causes, pairCauses(wrapped.Unwrap())...)
	}
	return causes
}

var pairEditions = []struct{ code, access string }{{"fw-a", "licensed"}, {"fw-b", "licensed"}, {"fw-c", "free"}}

func (f *pairFixture) edition(t *testing.T, code, access string, ordinal int) string {
	t.Helper()
	catalog := []byte(`{"catalog":{"groups":[{"id":"a","title":"Invented group ` + code + `","controls":[{"id":"a-2","title":"Invented control ` + code + `","parts":[{"prose":"Invented body ` + code + `"}]}]}]}}`)
	pairWrite(t, filepath.Join(f.files, code+".json"), catalog)
	//nolint:misspell // Registry fields follow the design.
	return fmt.Sprintf("  - code: %s\n    version: v1\n    name: Invented %s\n    publisher: Invented\n    language: en\n    access: %s\n    licence_kind: cc0\n    licence_url: https://example.invalid/license\n    ordinal: %d\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 2\n    files:\n      - path: %s.json\n        sha256: %s\n        size: %d\n        role: catalog\n        format: oscal-json\n", code, code, access, ordinal, code, pairDigest(catalog), len(catalog))
}

func pairVectors(code string, group, control int) proof.GrowthEdition {
	return proof.GrowthEdition{Code: code, Version: "v1", Controls: []proof.GrowthControl{
		{Citation: "A", Vector: []proof.VectorWeight{{Dim: group, Weight: 1}}},
		{Citation: "A-2", Vector: []proof.VectorWeight{{Dim: control, Weight: 1}}},
	}}
}

func newPairFixture(t *testing.T) *pairFixture {
	t.Helper()
	f := &pairFixture{proofRoundTrip: prepareProofRoundTrip(t)}
	t.Cleanup(func() {
		for _, rel := range []string{pairActiveRel, pairBaselineRel, pairTrialRel} {
			for _, name := range f.databases(t) {
				testpg.DropCorpusDatabase(t, f.admin, name, "vn/"+rel)
			}
		}
	})
	f.root = proofTestRoot(t)
	f.files = filepath.Join(f.root, "source")
	var registry strings.Builder
	registry.WriteString("frameworks:\n")
	growth := proof.GrowthFixture{Embedder: "synthetic"}
	for i, edition := range pairEditions {
		registry.WriteString(f.edition(t, edition.code, edition.access, i+1))
		growth.Editions = append(growth.Editions, pairVectors(edition.code, 10+i, i%2*2))
	}
	pairWrite(t, filepath.Join(f.root, "sources", "frameworks.yaml"), []byte(registry.String()))
	f.golden = []byte("id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\n" +
		"c1,needle,fw-c,v1,A-2,false,false,,accepted,\n" +
		"c3,licensed needle,fw-a,v1,A-2,false,false,,accepted,\n" +
		"c2,absent,absent,,,true,false,,accepted,\n")
	pairWrite(t, filepath.Join(f.files, "trachuan", "golden.csv"), f.golden)
	pairWrite(t, filepath.Join(f.files, "trachuan", "golden-review.yaml"), fmt.Appendf(nil, "reviews:\n  - release: '%s'\n    reviewer: coordinator\n    date: '2099-01-01'\n    csv_sha256: %s\n    added: []\n    rejected: []\n    retargeted: []\n    note: invented review\n", pairActiveRel, pairDigest(f.golden)))
	pairWrite(t, filepath.Join(f.files, "trachuan", "titles.csv"), []byte("code,version,citation,title\nfw-a,v1,A,Our group\nfw-a,v1,A-2,Our control\nfw-b,v1,A,Our other group\nfw-b,v1,A-2,Our other control\n"))
	var edges []byte
	for _, code := range []string{"fw-a", "fw-b"} {
		edges = fmt.Appendf(edges, `{"from":{"code":%[1]q,"version":"v1","citation":"A"},"to":{"code":%[1]q,"version":"v1","citation":"A-2"},"relation":"related","source":"nist-oscal"}`+"\n", code)
	}
	pairWrite(t, filepath.Join(f.files, "trachuan", "mapping-edges.jsonl"), edges)
	f.floors(t, "20981231", strings.Repeat("1", 64))
	var err error
	f.documents, _, err = proof.NewGrowthEmbedders(growth)
	require.NoError(t, err)
	f.env = proof.Env{
		Config: build.Config{SourceDir: f.files, WorkDir: f.work, RegistryPath: filepath.Join(f.root, "sources", "frameworks.yaml"), FloorsPath: filepath.Join(f.root, "sources", "frameworks-floors.yaml"),
			TempDir: filepath.Join(f.work, "tmp"), BuilderDatabaseURL: f.cfg.BuilderURL, BuilderTemplate: f.cfg.Template, PgDumpPath: f.cfg.PgDump, PgRestorePath: f.cfg.PgRestore},
		Work: f.work, ID: f.id, Table: parse.Default(), OCRCapture: ocr.CaptureService{}, Verify: f.verify,
	}
	f.locks, err = proof.LockProof(f.work, f.id)
	require.NoError(t, err)
	t.Cleanup(f.locks.Close)
	_, builder, err := proofBuilderConfig(f.env.Config)
	require.NoError(t, err)
	f.session, err = proofdb.AcquireHeld(t.Context(), f.work, f.id, builder, f.locks.ProofLock())
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.session.Close() })
	return f
}

func (f *pairFixture) floors(t *testing.T, rel, report string) {
	t.Helper()
	for path, floor := range map[string]int{filepath.Join(f.root, "sources", "frameworks-floors.yaml"): 1, filepath.Join(f.files, "trachuan", "floors.yaml"): 2} {
		pairWrite(t, path, fmt.Appendf(nil, "baselines:\n  - release: '%s'\n    report_sha256: %s\n    reviewer: coordinator\n    date: '2099-01-01'\n    lower_floor_reason: ''\n    floors:\n      open:\n        recall_at_8: %[3]d\n        mrr_at_8: %[3]d\n      filtered:\n        recall_at_8: %[3]d\n        mrr_at_8: %[3]d\n      abstention_balanced_accuracy: %[3]d\n", rel, report, floor))
	}
}

func (f *pairFixture) verify(_ context.Context, kind releaseverify.Kind, country, rel string, manifest, bundle []byte) (*releaseverify.Result, error) {
	if kind != releaseverify.Frameworks || country != "" || rel != pairActiveRel {
		return nil, errors.New("unexpected verification")
	}
	return &releaseverify.Result{Manifest: f.signed, ManifestBytes: bytes.Clone(manifest), BundleBytes: bytes.Clone(bundle), SHA256: pairDigest(manifest)}, nil
}

func (f *pairFixture) options(t *testing.T) build.RunOptions {
	t.Helper()
	return build.RunOptions{Config: f.env.Config, ParserTable: f.env.Table, PDFRuntime: build.NewLazyPDFRuntime(t.Context()), OCRCapture: f.env.OCRCapture}
}

func (f *pairFixture) buildActive(t *testing.T) proof.FrozenActiveBaseline {
	t.Helper()
	f.openActiveDatabase(t)
	err := build.RunWithOptions(t.Context(), pairActiveRel, io.Discard, f.documents, f.database, f.options(t), f.database.OpenCalibration)
	require.NoError(t, err, "%q", pairCauses(err))
	base := filepath.Join(f.work, pairActiveRel)
	report := pairRead(t, filepath.Join(base, "evaluate", "report.json"))
	var evaluated build.EvaluationReport
	require.NoError(t, json.Unmarshal(report, &evaluated))
	require.True(t, evaluated.QualityPass, "gaps %+v invariant %+v edges %+v downstream %+v floors %+v previous %+v", evaluated.Gaps, evaluated.Invariant, evaluated.RestoredEdges, evaluated.Downstream, evaluated.Floors, evaluated.PreviousDiff)
	identity := pairRead(t, filepath.Join(base, "build", "identity.jsonl"))
	dump := pairRead(t, filepath.Join(base, "build", "frameworks.dump"))
	built := pairRead(t, filepath.Join(base, "build", "build.json"))
	raw, err := json.Marshal(steprecipe.Dense())
	require.NoError(t, err)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var dense map[string]any
	require.NoError(t, decoder.Decode(&dense))
	f.signed = releaseverify.Manifest{
		"rel": pairActiveRel, "sequence": json.Number("7"), "build_artifact_sha256": pairDigest(built),
		"report":     map[string]any{"sha256": pairDigest(report), "quality_pass": true},
		"dump":       map[string]any{"object": "frameworks/" + pairActiveRel + "/frameworks.dump", "sha256": pairDigest(dump), "size": json.Number(fmt.Sprint(len(dump)))},
		"downstream": map[string]any{"version": json.Number("1"), "identity_sha256": pairDigest(identity), "changes_sha256": strings.Repeat("0", 64)},
		"recipes":    map[string]any{"dense": dense},
	}
	pair := []byte(`{"invented":"manifest"}`)
	inputs := filepath.Join(f.work, "release-inputs", "frameworks-"+pairActiveRel)
	pairWrite(t, filepath.Join(inputs, "manifest.json"), pair)
	pairWrite(t, filepath.Join(inputs, "manifest.sigstore.json"), []byte(`{"invented":"bundle"}`))
	pairWrite(t, filepath.Join(f.files, "trachuan", "previous-report.json"), report)
	pairWrite(t, filepath.Join(f.files, "trachuan", "previous-identity.jsonl"), identity)
	f.floors(t, pairActiveRel, pairDigest(report))
	return proof.FrozenActiveBaseline{Rel: pairActiveRel, ManifestSHA256: pairDigest(pair),
		Report: proof.Member{Size: int64(len(report)), SHA256: pairDigest(report)}, Identity: proof.Member{Size: int64(len(identity)), SHA256: pairDigest(identity)}, Dump: proof.Member{Size: int64(len(dump)), SHA256: pairDigest(dump)}}
}

func (f *pairFixture) freeze(t *testing.T, active proof.FrozenActiveBaseline) *proof.Frozen {
	t.Helper()
	read := func(rel string, trial bool) build.ProofRelease {
		options := f.options(t).WithPairVerifier(f.verify)
		options.TrialRetrieval4 = trial
		err := build.ProofSnapshot(t.Context(), rel, options)
		require.NoError(t, err, "%q", pairCauses(err))
		base := filepath.Join(f.work, rel)
		view, err := build.ReadProofRelease(t.Context(), base, options, pairRead(t, filepath.Join(base, ".run-mode")), pairRead(t, filepath.Join(base, "snapshot", "manifest.json")), true)
		require.NoError(t, err)
		return view
	}
	baseline, trial := read(pairBaselineRel, false), read(pairTrialRel, true)
	recipes := func(view build.ProofRelease) proof.FrozenModeRecipes {
		return proof.FrozenModeRecipes{Steps: view.Recipes, RetrievalDraft: view.RetrievalDraft, CalibrationPolicy: view.CalibrationPolicy}
	}
	signed, err := build.ReadProofSignedCases(f.golden, pairRead(t, filepath.Join(f.work, pairActiveRel, "evaluate", "report.json")))
	require.NoError(t, err)
	dense, err := json.Marshal(steprecipe.Dense())
	require.NoError(t, err)
	return pairStoredFreeze(t, proof.Frozen{
		ID: f.id,
		Pools: []proof.FrozenPool{{Name: "base", Versions: baseline.Versions,
			Baseline: proof.FrozenPoolRelease{Rel: pairBaselineRel, Mode: baseline.Mode, SnapshotSHA256: baseline.ManifestSHA256},
			Trial:    proof.FrozenPoolRelease{Rel: pairTrialRel, Mode: trial.Mode, SnapshotSHA256: trial.ManifestSHA256}}},
		Baseline: proof.FrozenBaseline{Active: active, Pools: map[string]proof.FrozenPoolInputs{"base": {
			Golden: proof.Member{Size: int64(len(f.golden)), SHA256: pairDigest(f.golden)}, MappedCasesSHA256: baseline.MappedCasesSHA256, CaseCounts: baseline.CaseCounts}}},
		Recipes:  map[string]proof.FrozenPoolRecipes{"base": {Baseline: recipes(baseline), Trial: recipes(trial)}},
		Runtime:  proof.FrozenRuntime{Current: dense, Predecessor: dense, Recorded: map[string]json.RawMessage{"two": dense, "eight": dense}},
		Evidence: map[string]proof.FrozenEvidence{pairActiveRel: {Cases: signed.Cases}, pairBaselineRel: {Cases: baseline.Cases}, pairTrialRel: {Cases: trial.Cases}},
	})
}

func pairStoredFreeze(t *testing.T, frozen proof.Frozen) *proof.Frozen {
	t.Helper()
	member := func(m proof.Member) proof.Member {
		if m.SHA256 == "" {
			return proof.Member{Size: 1, SHA256: pairDigest([]byte("invented"))}
		}
		return m
	}
	filler := member(proof.Member{})
	recipes, inputs, base := frozen.Recipes["base"], frozen.Baseline.Pools["base"], frozen.Pools[0]
	inputs.Review, inputs.LawReleases, inputs.LawInputs = filler, json.RawMessage(`[]`), map[string]proof.Member{}
	manifests := map[string]proof.Member{}
	for step := range recipes.Baseline.Steps {
		manifests[step] = filler
	}
	record := frozen
	record.Pools, record.Recipes = []proof.FrozenPool{base}, map[string]proof.FrozenPoolRecipes{"base": recipes}
	pools := map[string]proof.FrozenPoolInputs{"base": inputs}
	recorded := map[string]proof.FrozenRecordedRun{}
	for i, name := range []string{"two", "eight"} {
		pool := base
		pool.Name, pool.Baseline.Rel, pool.Trial.Rel = name, fmt.Sprintf("2099012%d", 2*i+1), fmt.Sprintf("2099012%d", 2*i+2)
		record.Pools, record.Recipes[name], pools[name] = append(record.Pools, pool), recipes, inputs
		recorded[name] = proof.FrozenRecordedRun{Rel: fmt.Sprintf("2099010%d", i+2), Dump: filler, Build: filler, Report: filler, Identity: filler, Golden: filler,
			LexicalRuntime: map[string]string{"go": "invented", "golang.org/x/text": "invented"}, Manifests: manifests}
	}
	active := frozen.Baseline.Active
	active.Sequence, active.PairManifest, active.PairBundle, active.Build, active.Golden = 7, filler, filler, filler, filler
	active.Report, active.Identity, active.Dump = member(active.Report), member(active.Identity), member(active.Dump)
	record.Baseline = proof.FrozenBaseline{Selection: filler, Active: active, Recorded: recorded, Floors: proof.FrozenFloors{Public: filler, Licensed: filler}, Pools: pools}
	record.Runtime.Executable = filler
	record.Fixtures = proof.FrozenFixtures{Embedded: map[string]proof.Member{"invented.json": filler}, Free: proof.FrozenFileBinding{Input: "proof/invented", Member: filler}}
	record.Holdout, record.Rules = proof.FrozenHoldout{Input: "proof/invented", Member: filler}, proof.PolicyRules()
	encoded, err := proof.NewFreezeRecord(record, map[string]proof.Member{})
	require.NoError(t, err)
	raw, err := proof.EncodeRecord(encoded)
	require.NoError(t, err)
	_, stored, err := proof.DecodeFreezeRecord(raw, frozen.ID)
	require.NoError(t, err, "%q", pairCauses(err))
	require.Len(t, stored.Pools, 3)
	stored.Pools, stored.Baseline.Recorded, stored.Evidence = stored.Pools[:1], nil, frozen.Evidence
	return &stored
}

func (f *pairFixture) openActiveDatabase(t *testing.T) {
	t.Helper()
	dense, err := json.Marshal(steprecipe.Dense())
	require.NoError(t, err)
	cache, err := proof.NewPinnedQueryCache(t.Context(), dense, &proofQuerySource{calls: map[string]int{}})
	require.NoError(t, err)
	_, builder, err := proofBuilderConfig(f.env.Config)
	require.NoError(t, err)
	f.database = newProofDatabase(f.session, f.work, builder, f.env.Table, cache)
}

func TestBuildPairs_SealsOnePairThroughOneCache(t *testing.T) {
	f := newPairFixture(t)
	frozen := f.freeze(t, f.buildActive(t))
	require.NoError(t, f.locks.LockReleases(frozen.ReferencedReleases()))
	services, err := proof.OpenRunServices(t.Context(), frozen, f.source, proofDocumentEmbedder{f.documents})
	require.NoError(t, err)
	require.Equal(t, map[string]int{"needle": 1, "licensed needle": 1, "absent": 1}, f.source.calls)
	f.database, err = newProofRunDatabase(f.session, f.env.Config, f.env.Table, services)
	require.NoError(t, err)
	counted := &countingRunDatabase{RunDatabase: f.database}

	pairs, err := proof.BuildPairs(t.Context(), f.env, frozen, f.locks, services, counted)
	require.NoError(t, err, "%q", pairCauses(err))
	require.Equal(t, []string{"build " + pairBaselineRel, "evaluate " + pairBaselineRel, "build " + pairTrialRel, "evaluate " + pairTrialRel}, counted.calls)
	for question, calls := range f.source.calls {
		require.Equal(t, 1, calls, question)
	}
	require.Len(t, pairs, 1)
	for _, built := range []proof.BuiltRelease{pairs[0].Baseline, pairs[0].Trial} {
		require.Len(t, built.Run.Report.Invariant.Callers, 3)
		require.Equal(t, "evaluated", built.Run.Report.Invariant.MixedCoverage)
		require.Len(t, built.Run.Cases, 3)
	}
	require.Nil(t, pairs[0].Baseline.Run.Entitled)
	require.NotNil(t, pairs[0].Trial.Run.Entitled)

	counted.calls = nil
	_, err = proof.BuildPairs(t.Context(), f.env, frozen, f.locks, services, counted)
	require.Equal(t, proof.CodeBuild, proof.Code(err))
	require.Empty(t, counted.calls)
	f.requireClean(t)
}
