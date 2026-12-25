//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func replayFrozen() *Frozen {
	f := pairsFrozen()
	f.Pools[0].Versions = [][2]string{{"fw-a", "v1"}}
	f.Pools[1].Versions = [][2]string{{"fw-a", "v1"}, {"fw-b", "v1"}}
	f.Baseline.Active.Dump = Member{Size: 1, SHA256: hexDigest("active dump")}
	f.Baseline.Active.Identity.Size = 2
	f.Baseline.Recorded = map[string]FrozenRecordedRun{
		"two": {Rel: twoRel, Dump: Member{Size: 3, SHA256: hexDigest("two dump")}, Identity: Member{Size: 4, SHA256: hexDigest("two identity")}},
	}
	evidence := func(name string) FrozenEvidence {
		return FrozenEvidence{
			Cases: []build.GoldenCase{{ID: name}}, Report: &build.EvaluationReport{Release: name, RecipeHashes: map[string]string{"parse": hexDigest(name)}},
			Controls: []build.Control{{Code: "fw-a", Version: "v1", Citation: name}}, RetrievalRecipe: json.RawMessage(`{"name":"` + name + `"}`),
			LexicalRuntime: map[string]string{"go": name},
		}
	}
	f.Evidence = map[string]FrozenEvidence{activeRel: evidence(activeRel), twoRel: evidence(twoRel)}
	return f
}

func replayPairs(t *testing.T, f *Frozen) []BuiltPair {
	t.Helper()
	var pairs []BuiltPair
	for _, pool := range f.Pools {
		built := func(role ReleaseRole, rel string) BuiltRelease {
			run := sealedRun(t, f, rel)
			run.Artifacts = map[string]build.ProofArtifact{
				"build/frameworks.dump":   {Size: 5, SHA256: hexDigest("dump " + rel)},
				"evaluate/identity.jsonl": {Size: 6, SHA256: hexDigest("identity " + rel)},
			}
			run.Report.RecipeHashes = map[string]string{"parse": hexDigest(rel)}
			run.Cases, run.Controls = []build.GoldenCase{{ID: rel}}, []build.Control{{Citation: rel}}
			run.RetrievalRecipe, run.LexicalRuntime = json.RawMessage(`{"name":"`+rel+`"}`), map[string]string{"go": rel}
			return BuiltRelease{Role: role, Pool: pool.Name, Run: run}
		}
		pairs = append(pairs, BuiltPair{Pool: pool.Name, Baseline: built(RoleBaseline, pool.Baseline.Rel), Trial: built(RoleTrial, pool.Trial.Rel)})
	}
	return pairs
}

func TestReplayReleases_ListsEveryReleaseOnceWithItsBinding(t *testing.T) {
	f := replayFrozen()
	releases, err := ReplayReleases(f, replayPairs(t, f))
	require.NoError(t, err)
	base, two := []VersionKey{{Code: "fw-a", Version: "v1"}}, []VersionKey{{Code: "fw-a", Version: "v1"}, {Code: "fw-b", Version: "v1"}}
	want := []struct {
		role     ReleaseRole
		pool     string
		rel      string
		recipe   int
		versions []VersionKey
		dump     Member
		identity Member
	}{
		{RoleSigned, "base", activeRel, 2, base, f.Baseline.Active.Dump, f.Baseline.Active.Identity},
		{RoleRecorded, "two", twoRel, 2, two, f.Baseline.Recorded["two"].Dump, f.Baseline.Recorded["two"].Identity},
		{RoleBaseline, "base", "20990111", 2, base, Member{5, hexDigest("dump 20990111")}, Member{6, hexDigest("identity 20990111")}},
		{RoleTrial, "base", "20990112", 4, base, Member{5, hexDigest("dump 20990112")}, Member{6, hexDigest("identity 20990112")}},
		{RoleBaseline, "two", "20990113", 2, two, Member{5, hexDigest("dump 20990113")}, Member{6, hexDigest("identity 20990113")}},
		{RoleTrial, "two", "20990114", 4, two, Member{5, hexDigest("dump 20990114")}, Member{6, hexDigest("identity 20990114")}},
	}
	require.Len(t, releases, len(want))
	for i, tc := range want {
		got := releases[i]
		require.Equal(t, tc.role, got.Role)
		require.Equal(t, tc.pool, got.Pool)
		require.Equal(t, tc.versions, got.Versions)
		require.Equal(t, tc.dump, got.Dump)
		require.Equal(t, tc.rel, got.LexicalRuntime["go"])
		require.Equal(t, tc.rel, got.Cases[0].ID)
		require.Equal(t, tc.rel, got.Controls[0].Citation)
		require.Equal(t, got.Report.RecipeHashes, got.Binding.RecipeHashes)
		require.Equal(t, ReleaseBinding{
			Rel: tc.rel, Recipe: tc.recipe, RecipeHashes: map[string]string{"parse": hexDigest(tc.rel)},
			RetrievalRecipe: json.RawMessage(`{"name":"` + tc.rel + `"}`), Identity: tc.identity,
		}, got.Binding)
	}
}

func TestReplayReleases_RefusesIncompleteEvidence(t *testing.T) {
	for name, change := range map[string]func(*Frozen, *[]BuiltPair){
		"no signed evidence":    func(f *Frozen, _ *[]BuiltPair) { delete(f.Evidence, activeRel) },
		"no recorded report":    func(f *Frozen, _ *[]BuiltPair) { f.Evidence[twoRel] = FrozenEvidence{} },
		"missing pair":          func(_ *Frozen, pairs *[]BuiltPair) { *pairs = (*pairs)[:1] },
		"pair order":            func(_ *Frozen, pairs *[]BuiltPair) { (*pairs)[0], (*pairs)[1] = (*pairs)[1], (*pairs)[0] },
		"baseline is the trial": func(_ *Frozen, pairs *[]BuiltPair) { (*pairs)[0].Baseline = (*pairs)[0].Trial },
		"no dump artifact": func(_ *Frozen, pairs *[]BuiltPair) {
			delete((*pairs)[0].Trial.Run.Artifacts, "build/frameworks.dump")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := replayFrozen()
			pairs := replayPairs(t, f)
			change(f, &pairs)
			releases, err := ReplayReleases(f, pairs)
			require.Equal(t, CodeInternal, Code(err))
			require.Error(t, err)
			require.Nil(t, releases)
		})
	}
}

func TestProofFreeze_KeepsWhatReplayNeedsForEveryOriginalRun(t *testing.T) {
	f := newFreezeFixture(t)
	frozen := f.freeze(t)
	type scored struct{ code, version, citation, parent string }
	for _, rel := range []string{activeRel, twoRel, eightRel} {
		evidence := frozen.Evidence[rel]
		var want, got []scored
		reduce := func(controls []build.Control) []scored {
			var out []scored
			for _, c := range controls {
				item := scored{code: c.Code, version: c.Version, citation: c.Citation}
				if c.Parent != nil {
					item.parent = *c.Parent
				}
				out = append(out, item)
			}
			return out
		}
		want = reduce(readJSONL[build.Control](t, filepath.Join(f.work, rel, "parse", "controls.jsonl")))
		got = reduce(evidence.Controls)
		require.NotEmpty(t, want)
		require.ElementsMatch(t, want, got, rel)
		require.Contains(t, got, scored{"fw-a", "v1", "A-2", "A"})
		require.Contains(t, string(evidence.RetrievalRecipe), `"status":"measured"`)
		require.Len(t, evidence.LexicalRuntime, 2)
		require.NotEmpty(t, evidence.Golden)
	}
}

func TestProofFreeze_RefusesAnotherPairAndAnotherRetrievalRecipe(t *testing.T) {
	f := newFreezeFixture(t)
	t.Run("signed retrieval recipe", func(t *testing.T) {
		recipes := f.signed["recipes"].(map[string]any)
		signed := recipes["retrieval"]
		t.Cleanup(func() { recipes["retrieval"] = signed })
		recipes["retrieval"] = map[string]any{"invented": true}
		_, err := Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeBinding, Code(err))
	})
	t.Run("recorded pair", func(t *testing.T) {
		path := filepath.Join(f.work, eightRel, "build", "manifest.json")
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		other := bytes.ReplaceAll(raw, []byte(steprecipe.Dense().Document.Language), []byte("invented"))
		require.NotEqual(t, raw, other)
		writePrivate(t, path, other)
		_, err = Freeze(t.Context(), f.env, f.pools)
		require.Equal(t, CodeRuntime, Code(err))
	})
}

func TestCheckRecordedGolden_RefusesARunWithoutItsCaseFile(t *testing.T) {
	require.NoError(t, checkRecordedGolden(build.ProofRecordedInfo{Golden: []byte("invented")}))
	for _, golden := range [][]byte{nil, {}} {
		require.Equal(t, CodeFreeze, Code(checkRecordedGolden(build.ProofRecordedInfo{Golden: golden})))
	}
}
