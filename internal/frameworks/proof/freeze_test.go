//go:build frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"danny.vn/trachuan/internal/frameworks/build"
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
	require.NoError(t, err)
	require.Equal(t, []string{"base", "two", "eight", "extra"}, []string{
		frozen.Pools[0].Name, frozen.Pools[1].Name, frozen.Pools[2].Name, frozen.Pools[3].Name,
	})
	require.Equal(t, build.ProofBaselineMode, frozen.Pools[0].Baseline.Mode)
	require.Equal(t, build.ProofTrialMode, frozen.Pools[0].Trial.Mode)
	require.Equal(t, PolicyRules(), frozen.Rules)
	require.Equal(t, "proof/"+testID+"/input/holdout.json", frozen.Holdout.Input)
	require.Contains(t, frozen.Fixtures.Embedded, "growth.json")
	require.Equal(t, "proof/"+testID+"/input/free.json", frozen.Fixtures.Free.Input)
	verified, locks, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.NoError(t, err)
	require.True(t, locks.Held(activeRel))
	require.True(t, locks.Held(twoRel))
	require.True(t, locks.Held(eightRel))
	require.True(t, locks.Held(extra.Trial))
	locks.Close()
	require.Equal(t, frozen.ManifestMember, verified.ManifestMember)
	require.NoError(t, os.Mkdir(filepath.Join(f.work, f.pools[0].Trial, "parse"), 0o700))
	_, err = VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.Equal(t, CodeInputChanged, Code(err))
	_, err = VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: false})
	require.NoError(t, err)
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
		writePrivate(t, filepath.Join(f.source, "trachuan", "titles.csv"), []byte("code,version,citation,title\nfw-a,v1,AA,Diff\n"))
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
		f.writeRecorded(t, twoRel, fixtureCodes[:2], []byte("id,question,framework_code,version_label,citation_norm,expect_abstain,expect_fail,notes,adjudication,reason\nc1,invented question,fw-a,v1,AA,false,false,,accepted,\n"))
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
		_, err := VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("changed staged input", func(t *testing.T) {
		for _, name := range []string{"baseline.json", "free.json", "holdout.json"} {
			t.Run(name, func(t *testing.T) {
				f := newFreezeFixture(t)
				f.freeze(t)
				f.stage(t, name, `{"drifted":true}`)
				_, err := VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
				require.Equal(t, CodeInputChanged, Code(err))
			})
		}
	})
	t.Run("changed runtime executable", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		writePrivate(t, f.env.Executable, []byte("rebuilt corpus binary"))
		_, err := VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("changed runtime recipe", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		drifted := steprecipe.Dense()
		drifted.Query.RuntimeLibrary = "onnxruntime 9.9.9"
		f.env.denseFn = func() retrieval.DenseRecipe { return drifted }
		_, err := VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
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
		_, err := VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("changed embedded fixture", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		f.env.Fixtures = fstest.MapFS{"growth.json": {Data: []byte(`{"invented":false}`)}}
		_, err := VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
	t.Run("changed active dump", func(t *testing.T) {
		f := newFreezeFixture(t)
		f.freeze(t)
		writePrivate(t, filepath.Join(f.work, activeRel, "build", "frameworks.dump"), []byte("drifted dump"))
		_, err := VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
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
		_, err = VerifyFreeze(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
		require.Equal(t, CodeInputChanged, Code(err))
	})
}
