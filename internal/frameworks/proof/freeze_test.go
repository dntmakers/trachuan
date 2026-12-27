//go:build frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestProofFreeze_ValidatesAndPublishes(t *testing.T) {
	f := newFreezeFixture(t)
	extra := Pool{Name: "extra", Baseline: "20990117", Trial: "20990118"}
	f.snapshot(t, extra.Baseline, poolCodes("extra"), false)
	f.snapshot(t, extra.Trial, poolCodes("extra"), true)
	f.stage(t, "holdout.json", "opaque binary \x00 holdout bytes never decoded")
	inputPools := []Pool{f.pools[2], extra, f.pools[0], f.pools[1]}
	frozen, err := Freeze(t.Context(), f.env, inputPools)
	require.NoError(t, err, "%v", errors.Unwrap(err))
	require.Equal(t, []string{"base", "two", "eight", "extra"}, []string{
		frozen.Pools[0].Name, frozen.Pools[1].Name, frozen.Pools[2].Name, frozen.Pools[3].Name,
	})
	require.Equal(t, build.ProofBaselineMode, frozen.Pools[0].Baseline.Mode)
	require.Equal(t, build.ProofTrialMode, frozen.Pools[0].Trial.Mode)
	require.Equal(t, PolicyRules(), frozen.Rules)
	require.Equal(t, "proof/"+testID+"/input/holdout.json", frozen.Holdout.Input)
	require.Contains(t, frozen.Fixtures.Embedded, "growth.json")
	require.Equal(t, "proof/"+testID+"/input/free.json", frozen.Fixtures.Free.Input)
	require.True(t, isHex64(frozen.Baseline.Pools["base"].MappedCasesSHA256))
	require.NotEmpty(t, frozen.Baseline.Pools["base"].CaseCounts)
	verified, locks, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.NoError(t, err)
	require.True(t, locks.Held(activeRel))
	require.True(t, locks.Held(twoRel))
	require.True(t, locks.Held(eightRel))
	require.True(t, locks.Held(extra.Trial))
	_, _, lockErr := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.Equal(t, CodeLocked, Code(lockErr))
	locks.Close()
	require.Equal(t, frozen.ManifestMember, verified.ManifestMember)
	require.NoError(t, os.Mkdir(filepath.Join(f.work, f.pools[0].Trial, "build"), 0o700))
	_, _, err = OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.Equal(t, CodeInputChanged, Code(err))
	verified, locks, err = OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: false})
	require.NoError(t, err)
	locks.Close()
	require.Equal(t, frozen.ManifestMember, verified.ManifestMember)
}

func TestProofFreeze_BindsPreparedParseRecipe(t *testing.T) {
	f := newFreezeFixture(t)
	frozen := f.freeze(t)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(frozen.Recipes["base"].Baseline.Steps["parse"], &parsed))
	require.Equal(t, float64(8), parsed["version"])
	require.Equal(t, "controls/2", parsed["parameters"].(map[string]any)["schema"])
	params := parsed["parameters"].(map[string]any)
	require.Equal(t, float64(2), params["ocr_gate"])
	require.Equal(t, float64(1), params["ocr_waivers"])
	parsers, ok := params["parsers"].([]any)
	require.True(t, ok)
	require.Len(t, parsers, 1)
	binding := parsers[0].(map[string]any)
	require.Equal(t, "nist-oscal-800-53", binding["id"])
	_, hasOCRPages := binding["ocr_pages"]
	require.True(t, hasOCRPages)
}

func TestProofFreeze_RejectsInvalidSelections(t *testing.T) {
	t.Run("later step exists", func(t *testing.T) {
		f := newFreezeFixture(t)
		require.NoError(t, os.Mkdir(filepath.Join(f.work, f.pools[0].Baseline, "parse"), 0o700))
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("mismatched snapshot pair", func(t *testing.T) {
		f := newFreezeFixture(t)
		writePrivate(t, filepath.Join(f.source, "trachuan", "titles.csv"), []byte("code,version,citation,title\nfw-a,v1,A-2,Diff\n"))
		other := "20990122"
		f.snapshot(t, other, poolCodes("base"), true)
		pools := []Pool{{Name: "base", Baseline: f.pools[0].Baseline, Trial: other}, f.pools[1], f.pools[2]}
		_, err := Freeze(t.Context(), f.env, pools)
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("swapped baseline and trial modes", func(t *testing.T) {
		f := newFreezeFixture(t)
		pools := []Pool{{Name: "base", Baseline: f.pools[0].Trial, Trial: f.pools[0].Baseline}, f.pools[1], f.pools[2]}
		_, err := Freeze(t.Context(), f.env, pools)
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("duplicate pool name", func(t *testing.T) {
		f := newFreezeFixture(t)
		pools := append([]Pool{}, f.pools...)
		pools = append(pools, Pool{Name: "base", Baseline: "20990123", Trial: "20990124"})
		_, err := Freeze(t.Context(), f.env, pools)
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("reused release id", func(t *testing.T) {
		f := newFreezeFixture(t)
		pools := []Pool{{Name: "base", Baseline: f.pools[0].Baseline, Trial: f.pools[0].Baseline}, f.pools[1], f.pools[2]}
		_, err := Freeze(t.Context(), f.env, pools)
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("reused active release id", func(t *testing.T) {
		f := newFreezeFixture(t)
		pools := []Pool{{Name: "base", Baseline: activeRel, Trial: f.pools[0].Trial}, f.pools[1], f.pools[2]}
		_, err := Freeze(t.Context(), f.env, pools)
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("incomparable extra pool", func(t *testing.T) {
		f := newFreezeFixture(t)
		extra := Pool{Name: "side", Baseline: "20990117", Trial: "20990118"}
		sideCodes := append([]string{}, fixtureCodes[:8]...)
		sideCodes = append(sideCodes, fixtureCodes[9])
		f.snapshot(t, extra.Baseline, sideCodes, false)
		f.snapshot(t, extra.Trial, sideCodes, true)
		_, err := Freeze(t.Context(), f.env, append(f.pools, extra))
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("wrong addition count", func(t *testing.T) {
		f := newFreezeFixture(t)
		badTwo := Pool{Name: "two", Baseline: "20990117", Trial: "20990118"}
		f.snapshot(t, badTwo.Baseline, fixtureCodes[:2], false)
		f.snapshot(t, badTwo.Trial, fixtureCodes[:2], true)
		f.buildOriginal(t, twoRel, fixtureCodes[:2], false)
		_, err := Freeze(t.Context(), f.env, []Pool{f.pools[0], badTwo, f.pools[2]})
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("changed floor between pools", func(t *testing.T) {
		f := newFreezeFixture(t)
		writePrivate(t, filepath.Join(f.source, "trachuan", "floors.yaml"), []byte(floorsYAML(activeRel, sum(f.report), 65)))
		extra := Pool{Name: "extra", Baseline: "20990117", Trial: "20990118"}
		f.snapshot(t, extra.Baseline, poolCodes("extra"), false)
		f.snapshot(t, extra.Trial, poolCodes("extra"), true)
		_, err := Freeze(t.Context(), f.env, append(f.pools, extra))
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("duplicate golden case id", func(t *testing.T) {
		f := newFreezeFixture(t)
		dup := goldenCSVHeader +
			"c1,invented question one,fw-a,v1,A-2,false,false,,accepted,\n" +
			"c1,invented question two,fw-a,v1,A-2,false,false,,accepted,\n"
		writePrivate(t, filepath.Join(f.source, "trachuan", "golden.csv"), []byte(dup))
		writePrivate(t, filepath.Join(f.source, "trachuan", "golden-review.yaml"), []byte(goldenReviewYAML(sum([]byte(dup)))))
		extra := Pool{Name: "extra", Baseline: "20990117", Trial: "20990118"}
		f.snapshot(t, extra.Baseline, poolCodes("extra"), false)
		f.snapshot(t, extra.Trial, poolCodes("extra"), true)
		_, err := Freeze(t.Context(), f.env, append(f.pools, extra))
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("unresolved golden citation", func(t *testing.T) {
		f := newFreezeFixture(t)
		bad := goldenCSVHeader +
			"c1,invented question,fw-a,v1,ZZ-99,false,false,,accepted,\n"
		writePrivate(t, filepath.Join(f.source, "trachuan", "golden.csv"), []byte(bad))
		writePrivate(t, filepath.Join(f.source, "trachuan", "golden-review.yaml"), []byte(goldenReviewYAML(sum([]byte(bad)))))
		extra := Pool{Name: "extra", Baseline: "20990117", Trial: "20990118"}
		f.snapshot(t, extra.Baseline, poolCodes("extra"), false)
		f.snapshot(t, extra.Trial, poolCodes("extra"), true)
		_, err := Freeze(t.Context(), f.env, append(f.pools, extra))
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("failing snapshot OCR verifier", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.env.OCRCapture = failingOCRCapture{base: f.env.OCRCapture, match: twoRel, err: errors.New("ocr drift")}
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeBinding, Code(err))
		f.env.OCRCapture = failingOCRCapture{base: f.env.OCRCapture.(failingOCRCapture).base, match: f.pools[0].Baseline, err: errors.New("ocr drift")}
		_, err = Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("active golden mismatch with signed report", func(t *testing.T) {
		f := newFreezeFixture(t)
		writePrivate(t, filepath.Join(f.work, activeRel, "snapshot", "trachuan", "golden.csv"), []byte(goldenCSVHeader))
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeBinding, Code(err))
	})
	t.Run("tampered recorded step manifest", func(t *testing.T) {
		f := newFreezeFixture(t)
		writePrivate(t, filepath.Join(f.work, twoRel, "parse", "manifest.json"), []byte(`{"invented":"parse"}`))
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeBinding, Code(err))
	})
	t.Run("tampered recorded report", func(t *testing.T) {
		f := newFreezeFixture(t)
		path := filepath.Join(f.work, twoRel, "evaluate", "report.json")
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		writePrivate(t, path, []byte(strings.Replace(string(raw), `"restored":true`, `"restored":false`, 1)))
		_, err = Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeBinding, Code(err))
	})
	t.Run("missing embedded growth fixture", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.env.Fixtures = fstest.MapFS{}
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeFreeze, Code(err))
	})
	t.Run("locked release", func(t *testing.T) {
		f := newFreezeFixture(t)
		_, lock, err := build.OpenRelease(f.work, f.pools[1].Trial, false)
		require.NoError(t, err)
		t.Cleanup(func() { _ = lock.Close() })
		require.NoError(t, unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB))
		_, err = Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeLocked, Code(err))
	})
	t.Run("locked proof", func(t *testing.T) {
		f := newFreezeFixture(t)
		held, err := LockProof(f.work, testID)
		require.NoError(t, err)
		t.Cleanup(held.Close)
		_, err = Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeLocked, Code(err))
	})
	t.Run("wrong active sequence", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.stage(t, "baseline.json", `{"active":{"manifest_sha256":"`+sum(f.pairManifest)+`","rel":"`+activeRel+`","sequence":8},"recorded":{"eight":"`+eightRel+`","two":"`+twoRel+`"}}`)
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeBinding, Code(err))
	})
	t.Run("missing recorded step manifest", func(t *testing.T) {
		f := newFreezeFixture(t)
		require.NoError(t, os.Remove(filepath.Join(f.work, twoRel, "evaluate", "manifest.json")))
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeIO, Code(err))
	})
	t.Run("already published", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeIO, Code(err))
	})
	t.Run("cancelled context", func(t *testing.T) {
		f := newFreezeFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := Freeze(ctx, f.env, f.pools)
		require.Equal(t, CodeCancelled, Code(err))
	})
	t.Run("symlinked staged input", func(t *testing.T) {
		f := newFreezeFixture(t)
		target := filepath.Join(t.TempDir(), "holdout.json")
		writePrivate(t, target, []byte("outside"))
		holdout := filepath.Join(f.work, "proof", testID, "input", "holdout.json")
		require.NoError(t, os.Remove(holdout))
		require.NoError(t, os.Symlink(target, holdout))
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeUnsafePath, Code(err))
	})
}

func TestTrialProof_RejectsInputDrift(t *testing.T) {
	t.Run("changed snapshot member", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		path := filepath.Join(f.work, f.pools[0].Baseline, "snapshot", "files", "fw-a.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"changed":true}`), 0o600))
		_, _, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("changed staged input", func(t *testing.T) {
		for _, name := range []string{"baseline.json", "free.json", "holdout.json"} {
			t.Run(name, func(t *testing.T) {
				f := newFreezeFixture(t)
				f.freeze(t)
				f.stage(t, name, `{"drifted":true}`)
				_, _, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
				require.Equal(t, CodeInputChanged, Code(err))
			})
		}
	})
	t.Run("changed runtime executable", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		writePrivate(t, f.env.Executable, []byte("rebuilt corpus binary"))
		_, _, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("changed runtime recipe", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		drifted := steprecipe.Dense()
		drifted.Query.RuntimeLibrary = "onnxruntime 9.9.9"
		f.env.denseFn = func() retrieval.DenseRecipe { return drifted }
		_, _, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("changed compiled rule", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		f.env.rulesFn = func() Rules {
			r := PolicyRules()
			r.Limit = 10
			return r
		}
		_, _, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("changed embedded fixture", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		f.env.Fixtures = fstest.MapFS{"growth.json": {Data: []byte(`{"invented":false}`)}}
		_, _, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("changed active dump", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		writePrivate(t, filepath.Join(f.work, activeRel, "build", "frameworks.dump"), []byte("drifted dump"))
		_, _, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("missing frozen release returns input_changed", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		require.NoError(t, os.RemoveAll(filepath.Join(f.work, f.pools[0].Trial)))
		_, _, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("contended frozen release returns locked", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		_, lock, err := build.OpenRelease(f.work, f.pools[0].Trial, false)
		require.NoError(t, err)
		t.Cleanup(func() { _ = lock.Close() })
		require.NoError(t, unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB))
		_, _, err = OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeLocked, Code(err))
	})
	t.Run("tampered freeze manifest rule", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		manifestPath := filepath.Join(f.work, "proof", testID, "freeze", "manifest.json")
		raw, err := os.ReadFile(manifestPath)
		require.NoError(t, err)
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		doc["rules"].(map[string]any)["limit"] = 10
		updated, err := json.Marshal(doc)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(manifestPath, updated, 0o600))
		_, _, err = OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
}

type failingOCRCapture struct {
	base  build.OCRCapture
	match string
	err   error
}

func (f failingOCRCapture) Capture(ctx context.Context, req build.OCRCaptureRequest) ([]build.CapturedFile, error) {
	return f.base.Capture(ctx, req)
}
func (f failingOCRCapture) Verify(root string, reg *registry.Registry, bound map[string]string, selection int) error {
	if strings.Contains(root, f.match) {
		return f.err
	}
	return f.base.Verify(root, reg, bound, selection)
}
func (f failingOCRCapture) Gate(root string, reg *registry.Registry, bound map[string]string, waivers, approvals []byte, selection int) (map[build.OCREditionKey]build.OCRGateDecision, error) {
	return f.base.Gate(root, reg, bound, waivers, approvals, selection)
}
func (f failingOCRCapture) MemberLimit(path string) (int64, bool) {
	limiter, ok := f.base.(interface{ MemberLimit(string) (int64, bool) })
	if !ok {
		return 0, false
	}
	return limiter.MemberLimit(path)
}

var _ parse.Table
