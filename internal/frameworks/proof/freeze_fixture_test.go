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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

const (
	activeRel = "20990101"
	twoRel    = "20990102"
	eightRel  = "20990103"
)

var fixtureCodes = []string{"fw-a", "fw-b", "fw-c", "fw-d", "fw-e", "fw-f", "fw-g", "fw-h", "fw-i", "fw-j"}

type freezeFixture struct {
	root, work, source string
	env                Env
	pools              []Pool
	signed             releaseverify.Manifest
	pairManifest       []byte
	report             []byte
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
	golden := []byte("id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\nc1,invented question,fw-a,v1,AA,false,false,,accepted,\n")
	writePrivate(t, filepath.Join(f.source, "trachuan", "golden.csv"), golden)
	writePrivate(t, filepath.Join(f.source, "trachuan", "golden-review.yaml"), []byte(goldenReviewYAML(sum(golden))))
	f.report = []byte(`{"version":1,"rel":"` + activeRel + `","case_file_sha256":"` + sum(golden) + `","quality_pass":true,"cases":[]}`)
	identity := identityBytes(t, activeRel, poolCodes("base"))
	writePrivate(t, filepath.Join(f.source, "trachuan", "previous-report.json"), f.report)
	writePrivate(t, filepath.Join(f.source, "trachuan", "previous-identity.jsonl"), identity)
	writePrivate(t, filepath.Join(root, "sources", "frameworks-floors.yaml"), []byte(floorsYAML(activeRel, sum(f.report), 50)))
	writePrivate(t, filepath.Join(f.source, "trachuan", "floors.yaml"), []byte(floorsYAML(activeRel, sum(f.report), 60)))
	f.pairManifest = []byte(`{"invented":"manifest"}`)
	writePrivate(t, filepath.Join(f.work, "release-inputs", "frameworks-"+activeRel, "manifest.json"), f.pairManifest)
	writePrivate(t, filepath.Join(f.work, "release-inputs", "frameworks-"+activeRel, "manifest.sigstore.json"), []byte(`{"invented":"bundle"}`))
	dump, buildJSON := []byte("invented signed dump"), []byte(`{"invented":"build"}`)
	f.writeRun(t, activeRel, map[string][]byte{
		"build/frameworks.dump": dump, "build/build.json": buildJSON, "evaluate/report.json": f.report,
		"evaluate/identity.jsonl": identity, "snapshot/trachuan/golden.csv": golden,
	})
	f.signed = signedManifest(t, f.report, identity, dump, buildJSON)
	f.env = Env{
		Work: f.work, ID: testID, Executable: filepath.Join(root, "bin", "corpus"),
		Table: parse.Default(), Verify: f.verify,
		Fixtures: fstest.MapFS{"growth.json": {Data: []byte(`{"invented":true}`)}},
	}
	writePrivate(t, f.env.Executable, []byte("invented executable"))
	rel := 20990111
	for _, name := range []string{"base", "two", "eight"} {
		pool := Pool{Name: name, Baseline: fmt.Sprint(rel), Trial: fmt.Sprint(rel + 1)}
		f.snapshot(t, pool.Baseline, poolCodes(name), false)
		f.snapshot(t, pool.Trial, poolCodes(name), true)
		f.pools = append(f.pools, pool)
		rel += 2
	}
	for rel, name := range map[string]string{twoRel: "two", eightRel: "eight"} {
		f.writeRecorded(t, rel, poolCodes(name), golden)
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
	options := build.RunOptions{ParserTable: parse.Default(), PDFRuntime: build.NewLazyPDFRuntime(t.Context()), OCRCapture: ocr.CaptureService{}, TrialRetrieval4: trial}
	err := build.ProofSnapshot(t.Context(), rel, options.WithPairVerifier(f.verify))
	require.NoError(t, err, "%v", errors.Unwrap(err))
}

func (f *freezeFixture) writeRun(t *testing.T, rel string, files map[string][]byte) {
	t.Helper()
	_, lock, err := build.OpenRelease(f.work, rel, true)
	require.NoError(t, err)
	require.NoError(t, lock.Close())
	for name, data := range files {
		writePrivate(t, filepath.Join(f.work, rel, name), data)
	}
}

func (f *freezeFixture) writeRecorded(t *testing.T, rel string, codes []string, golden []byte) {
	t.Helper()
	base := filepath.Join(f.work, f.pools[0].Baseline)
	marker, err := os.ReadFile(filepath.Join(base, ".run-mode"))
	require.NoError(t, err)
	manifest, err := os.ReadFile(filepath.Join(base, "snapshot", "manifest.json"))
	require.NoError(t, err)
	view, err := build.ReadProofRelease(base, parse.Default(), marker, manifest, true)
	require.NoError(t, err)
	var recipe map[string]any
	require.NoError(t, json.Unmarshal(view.Recipes["build"], &recipe))
	dump, identity := []byte("invented recorded dump "+rel), identityBytes(t, rel, codes)
	buildJSON, err := json.Marshal(map[string]any{
		"case_counts": []any{}, "dump": map[string]any{"sha256": sum(dump), "size": len(dump)}, "recipe": recipe,
		"retrieval_recipe": recipe["parameters"].(map[string]any)["retrieval_recipe"],
		"downstream":       map[string]any{"version": 1, "identity_sha256": sum(identity), "changes_sha256": strings.Repeat("0", 64), "previous": nil},
	})
	require.NoError(t, err)
	files := map[string][]byte{
		"build/frameworks.dump": dump, "build/build.json": buildJSON, "evaluate/report.json": []byte(`{"invented":"report"}`),
		"evaluate/identity.jsonl": identity, "snapshot/trachuan/golden.csv": golden,
	}
	for _, step := range originalSteps {
		files[step+"/manifest.json"] = []byte(`{"invented":"` + step + `"}`)
	}
	f.writeRun(t, rel, files)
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
	return releaseverify.Manifest{
		"rel": activeRel, "sequence": json.Number("7"), "build_artifact_sha256": sum(buildJSON),
		"report":     map[string]any{"sha256": sum(report), "quality_pass": true},
		"dump":       map[string]any{"object": "frameworks/" + activeRel + "/frameworks.dump", "sha256": sum(dump), "size": json.Number(fmt.Sprint(len(dump)))},
		"downstream": map[string]any{"version": json.Number("1"), "identity_sha256": sum(identity), "changes_sha256": strings.Repeat("0", 64)},
		"recipes":    map[string]any{"dense": dense},
	}
}

func identityBytes(t *testing.T, rel string, codes []string) []byte {
	t.Helper()
	identity := downstream.Identity{Header: downstream.IdentityHeader{Version: downstream.FormatVersion, Rel: rel, LawBasis: map[string]string{}}}
	url := "https://example.invalid/license"
	for i, code := range codes {
		identity.Versions = append(identity.Versions, downstream.VersionRecord{
			ID: downstream.VersionKey{Code: code, Version: "v1"}, Name: "Invented " + code, Publisher: "Invented",
			Language: "en", Ordinal: i + 1, Access: "free", LicenceKind: "cc0", LicenceURL: &url,
		})
	}
	var buf bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&buf, identity))
	return buf.Bytes()
}

func catalog(code string) []byte {
	return []byte(`{"catalog":{"groups":[{"id":"aa","title":"invented ` + code + `"}]}}`)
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
		fmt.Fprintf(&out, "  - code: %s\n    version: v1\n    name: Invented %s\n    publisher: Invented\n    language: en\n    access: free\n    licence_kind: cc0\n    licence_url: https://example.invalid/license\n    ordinal: %d\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 1\n    files:\n      - path: %s.json\n        sha256: %s\n        size: %d\n        role: catalog\n        format: oscal-json\n", code, code, i+1, code, sum(data), len(data))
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
