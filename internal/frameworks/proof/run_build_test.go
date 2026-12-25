//go:build frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func hexDigest(name string) string { return sum([]byte(name)) }

func pairsFrozen() *Frozen {
	f := &Frozen{
		ID: testID,
		Baseline: FrozenBaseline{
			Active: FrozenActiveBaseline{Rel: activeRel, ManifestSHA256: hexDigest("signed"), Identity: Member{SHA256: hexDigest("identity")}, Report: Member{SHA256: hexDigest("report")}},
			Pools:  map[string]FrozenPoolInputs{},
		},
		Recipes: map[string]FrozenPoolRecipes{},
	}
	entitled := hexDigest("entitled engine")
	for i, name := range []string{"base", "two"} {
		rels := [][2]string{{"20990111", "20990112"}, {"20990113", "20990114"}}[i]
		f.Pools = append(f.Pools, FrozenPool{
			Name:     name,
			Baseline: FrozenPoolRelease{Rel: rels[0], Mode: build.ProofBaselineMode, SnapshotSHA256: sum([]byte("snapshot " + rels[0]))},
			Trial:    FrozenPoolRelease{Rel: rels[1], Mode: build.ProofTrialMode, SnapshotSHA256: sum([]byte("snapshot " + rels[1]))},
		})
		f.Baseline.Pools[name] = FrozenPoolInputs{
			Golden: Member{SHA256: hexDigest("golden " + name)}, MappedCasesSHA256: hexDigest("cases " + name),
			CaseCounts: []build.GoldenCaseCount{{Code: name, Version: "v1", Accepted: 1}},
		}
		f.Recipes[name] = FrozenPoolRecipes{
			Baseline: FrozenModeRecipes{Steps: map[string]json.RawMessage{"parse": json.RawMessage(`{"name":"parse"}`), "build": json.RawMessage(`{"version":2}`)}, RetrievalDraft: json.RawMessage(`{"version":2}`),
				CalibrationPolicy: build.ProofCalibrationPolicy{Name: "two", PairVersion: 1, PublicEngineSHA256: hexDigest("engine")}},
			Trial: FrozenModeRecipes{Steps: map[string]json.RawMessage{"parse": json.RawMessage(`{"name":"parse"}`), "build": json.RawMessage(`{"version":4}`)}, RetrievalDraft: json.RawMessage(`{"version":4}`),
				CalibrationPolicy: build.ProofCalibrationPolicy{Name: "four", PairVersion: 2, PublicEngineSHA256: hexDigest("engine"), EntitledEngineSHA256: &entitled}},
		}
	}
	return f
}

func sealedRun(t *testing.T, f *Frozen, rel string) build.ProofBuiltRun {
	t.Helper()
	for _, pool := range f.Pools {
		inputs, frozen, recipes, proofMode := f.Baseline.Pools[pool.Name], pool.Baseline, f.Recipes[pool.Name].Baseline, build.ProofBaselineMode
		if rel == pool.Trial.Rel {
			frozen, recipes, proofMode = pool.Trial, f.Recipes[pool.Name].Trial, ""
		} else if rel != pool.Baseline.Rel {
			continue
		}
		var run build.ProofBuiltRun
		raw := []byte(`{"previous":{"rel":"` + activeRel + `","report_sha256":"` + f.Baseline.Active.Report.SHA256 + `"}}`)
		require.NoError(t, json.Unmarshal(raw, &run.Report))
		record := build.CalibrationRecord{CaseFileSHA256: inputs.Golden.SHA256, QueryEmbedderRecipeSHA256: steprecipe.Dense().QueryHash}
		run.Release, run.Mode, run.ProofMode, run.Public = rel, frozen.Mode, proofMode, record
		if recipes.CalibrationPolicy.EntitledEngineSHA256 != nil {
			entitled := record
			run.Entitled = &entitled
		}
		run.Manifests = map[string][]byte{"snapshot": []byte("snapshot " + rel)}
		run.Recipes, run.RetrievalDraft, run.CalibrationPolicy = recipes.Steps, recipes.RetrievalDraft, recipes.CalibrationPolicy
		run.Previous = &build.DownstreamPrevious{Rel: activeRel, ManifestSHA256: f.Baseline.Active.ManifestSHA256, IdentitySHA256: f.Baseline.Active.Identity.SHA256}
		run.CaseFileSHA256, run.MappedCasesSHA256, run.CaseCounts = inputs.Golden.SHA256, inputs.MappedCasesSHA256, inputs.CaseCounts
		return run
	}
	t.Fatal("unknown release")
	return build.ProofBuiltRun{}
}

type builderFixture struct {
	t      *testing.T
	frozen *Frozen
	calls  []string
	runErr map[string]error
	change map[string]func(*build.ProofBuiltRun)
}

func (b *builderFixture) builder() pairBuilder {
	return pairBuilder{
		run: func(_ context.Context, rel string, trial bool) error {
			mode := "2"
			if trial {
				mode = "4"
			}
			b.calls = append(b.calls, "build "+rel+" "+mode)
			return b.runErr[rel]
		},
		read: func(_ context.Context, rel string) (build.ProofBuiltRun, error) {
			b.calls = append(b.calls, "read "+rel)
			run := sealedRun(b.t, b.frozen, rel)
			if change := b.change[rel]; change != nil {
				change(&run)
			}
			return run, nil
		},
	}
}

func TestPairBuilder_BuildsOnePairPerPoolInFrozenOrder(t *testing.T) {
	b := &builderFixture{t: t, frozen: pairsFrozen()}
	pairs, err := b.builder().build(t.Context(), b.frozen)
	require.NoError(t, err)
	require.Equal(t, []string{
		"build 20990111 2", "read 20990111", "build 20990112 4", "read 20990112",
		"build 20990113 2", "read 20990113", "build 20990114 4", "read 20990114",
	}, b.calls)
	require.Len(t, pairs, 2)
	for i, pool := range b.frozen.Pools {
		require.Equal(t, pool.Name, pairs[i].Pool)
		require.Equal(t, BuiltRelease{Role: RoleBaseline, Pool: pool.Name, Run: sealedRun(t, b.frozen, pool.Baseline.Rel)}, pairs[i].Baseline)
		require.Equal(t, BuiltRelease{Role: RoleTrial, Pool: pool.Name, Run: sealedRun(t, b.frozen, pool.Trial.Rel)}, pairs[i].Trial)
	}
}

func TestPairBuilder_StopsAtTheFirstFailure(t *testing.T) {
	plain := errors.New("invented")
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"uncoded", plain, CodeBuild},
		{"restore", WithCode(CodeRestore, plain), CodeRestore},
		{"internal deadline", context.DeadlineExceeded, CodeBuild},
		{"internal deadline beside runtime", errors.Join(ErrProofRuntime, context.DeadlineExceeded), CodeRuntime},
		{"cleanup", WithCode(CodeCleanup, plain), CodeCleanup},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &builderFixture{t: t, frozen: pairsFrozen(), runErr: map[string]error{"20990112": tc.err}}
			pairs, err := b.builder().build(t.Context(), b.frozen)
			require.Nil(t, pairs)
			require.Equal(t, tc.want, Code(err))
			require.Equal(t, []string{"build 20990111 2", "read 20990111", "build 20990112 4"}, b.calls)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b := &builderFixture{t: t, frozen: pairsFrozen()}
	_, err := b.builder().build(ctx, b.frozen)
	require.Equal(t, CodeCancelled, Code(err))
	require.Empty(t, b.calls)
}

func TestPairBuilder_ComparesEverythingTheFreezeBinds(t *testing.T) {
	other := hexDigest("other")
	for name, change := range map[string]func(*build.ProofBuiltRun){
		"release":    func(r *build.ProofBuiltRun) { r.Release = activeRel },
		"mode":       func(r *build.ProofBuiltRun) { r.Mode = build.ProofBaselineMode },
		"proof mode": func(r *build.ProofBuiltRun) { r.ProofMode = build.ProofBaselineMode },
		"snapshot":   func(r *build.ProofBuiltRun) { r.Manifests = map[string][]byte{"snapshot": []byte("other")} },
		"changed step recipe": func(r *build.ProofBuiltRun) {
			r.Recipes = map[string]json.RawMessage{"parse": r.Recipes["parse"], "build": json.RawMessage(`{"version":5}`)}
		},
		"missing step recipe":     func(r *build.ProofBuiltRun) { r.Recipes = map[string]json.RawMessage{"parse": r.Recipes["parse"]} },
		"retrieval draft":         func(r *build.ProofBuiltRun) { r.RetrievalDraft = json.RawMessage(`{"version":2}`) },
		"calibration name":        func(r *build.ProofBuiltRun) { r.CalibrationPolicy.Name = "other" },
		"calibration engine":      func(r *build.ProofBuiltRun) { r.CalibrationPolicy.PublicEngineSHA256 = other },
		"entitled engine":         func(r *build.ProofBuiltRun) { r.CalibrationPolicy.EntitledEngineSHA256 = &other },
		"missing entitled engine": func(r *build.ProofBuiltRun) { r.CalibrationPolicy.EntitledEngineSHA256 = nil },
		"public query recipe":     func(r *build.ProofBuiltRun) { r.Public.QueryEmbedderRecipeSHA256 = other },
		"public case file":        func(r *build.ProofBuiltRun) { r.Public.CaseFileSHA256 = other },
		"entitled query recipe":   func(r *build.ProofBuiltRun) { r.Entitled.QueryEmbedderRecipeSHA256 = other },
		"entitled case file":      func(r *build.ProofBuiltRun) { r.Entitled.CaseFileSHA256 = other },
		"entitled record":         func(r *build.ProofBuiltRun) { r.Entitled = nil },
		"case file":               func(r *build.ProofBuiltRun) { r.CaseFileSHA256 = other },
		"mapped cases":            func(r *build.ProofBuiltRun) { r.MappedCasesSHA256 = other },
		"case counts":             func(r *build.ProofBuiltRun) { r.CaseCounts = nil },
		"predecessor":             func(r *build.ProofBuiltRun) { r.Previous.IdentitySHA256 = other },
		"missing predecessor":     func(r *build.ProofBuiltRun) { r.Previous = nil },
		"predecessor report":      func(r *build.ProofBuiltRun) { r.Report.Previous.ReportSHA256 = other },
		"missing report":          func(r *build.ProofBuiltRun) { r.Report.Previous = nil },
	} {
		t.Run(name, func(t *testing.T) {
			b := &builderFixture{t: t, frozen: pairsFrozen(), change: map[string]func(*build.ProofBuiltRun){"20990112": change}}
			pairs, err := b.builder().build(t.Context(), b.frozen)
			require.Nil(t, pairs)
			require.Equal(t, CodeBuild, Code(err))
			require.Len(t, b.calls, 4)
		})
	}
}

type observedRunDatabase struct {
	failingRunDatabase
	builds *int
}

func (d observedRunDatabase) Build(ctx context.Context, req build.DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	*d.builds++
	return d.failingRunDatabase.Build(ctx, req, load)
}

func (observedRunDatabase) OpenCalibration(context.Context, *pgx.Conn) (build.CalibrationEngine, func(), error) {
	return nil, nil, errors.New("invented")
}

func (d observedRunDatabase) Restore(context.Context, string, Member, func(context.Context, RestoredDatabase) error) error {
	return d.err
}

func TestBuildPairs_ChecksItsInputsAndRefusesARetry(t *testing.T) {
	f := newFreezeFixture(t)
	created := f.freeze(t)
	frozen, locks, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.NoError(t, err)
	defer locks.Close()
	require.Equal(t, created.Evidence, frozen.Evidence)
	require.ElementsMatch(t, frozen.ReferencedReleases(), mapKeys(frozen.Evidence))
	for rel, evidence := range frozen.Evidence {
		require.Len(t, evidence.Cases, 2, rel)
		require.Equal(t, "invented positive", evidence.Cases[0].Question)
		require.Equal(t, "fw:fw-a:v1#A-2", evidence.Cases[0].Target)
		original := rel == activeRel || rel == twoRel || rel == eightRel
		require.Equal(t, original, evidence.Report != nil)
		if original {
			require.Equal(t, rel, evidence.Report.Release)
			require.Equal(t, mustRead(t, f.work, rel+"/evaluate/report.json"), evidence.ReportRaw)
			require.Equal(t, f.golden, evidence.Golden)
		}
	}
	services, err := OpenRunServices(t.Context(), frozen, validVectorSource(), syntheticEmbedder{})
	require.NoError(t, err)
	builds := 0
	database := observedRunDatabase{failingRunDatabase: failingRunDatabase{WithCode(CodeRestore, errors.New("invented"))}, builds: &builds}

	for name, call := range map[string]func() ([]BuiltPair, error){
		"other proof services": func() ([]BuiltPair, error) {
			return BuildPairs(t.Context(), f.env, frozen, locks, &RunServices{queries: services.queries, documents: services.documents, proof: "other"}, database)
		},
		"no services": func() ([]BuiltPair, error) { return BuildPairs(t.Context(), f.env, frozen, locks, nil, database) },
		"no database": func() ([]BuiltPair, error) { return BuildPairs(t.Context(), f.env, frozen, locks, services, nil) },
		"no locks":    func() ([]BuiltPair, error) { return BuildPairs(t.Context(), f.env, frozen, nil, services, database) },
		"other work": func() ([]BuiltPair, error) {
			env := f.env
			env.Config.WorkDir = f.root
			return BuildPairs(t.Context(), env, frozen, locks, services, database)
		},
	} {
		pairs, callErr := call()
		require.Nil(t, pairs, name)
		require.Equal(t, CodeInternal, Code(callErr), name)
	}
	require.Zero(t, builds)

	pairs, err := BuildPairs(t.Context(), f.env, frozen, locks, services, database)
	require.Nil(t, pairs)
	require.Equal(t, CodeRestore, Code(err))
	require.Equal(t, 1, builds)
	_, err = BuildPairs(t.Context(), f.env, frozen, locks, services, database)
	require.Equal(t, CodeBuild, Code(err))
	require.Equal(t, 1, builds)
	locks.Close()
	_, _, err = OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.Error(t, err)
}

func mustRead(t *testing.T, work, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(work, filepath.FromSlash(name)))
	require.NoError(t, err)
	return data
}

func mapKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}
