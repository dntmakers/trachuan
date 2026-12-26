//go:build frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

type runFixture struct {
	frozen  *Frozen
	pairs   []BuiltPair
	cache   *PinnedQueryCache
	calls   []string
	fail    map[string]error
	engines map[string]retentionEngine
	pools   map[string]PoolSnapshot
	scores  map[string]retentionEngine
	parity  map[string]GateResult
	lookups map[string][]string
}

func newRunFixture(t *testing.T, changes ...func(*matrixFixture)) *runFixture {
	t.Helper()
	m := newMatrix("base", "two")
	for name := range m.cases {
		m.cases[name] = outcomeCases()
	}
	m.mixed = []string{"fw-b", "fw-c"}
	m.scored = func(rel string, cases []build.GoldenCase) []build.CaseResult {
		return runScores(t, ReplayRelease{Binding: ReleaseBinding{Rel: rel}, Cases: cases, Controls: outcomeControls()}, answered)
	}
	for _, change := range changes {
		change(m)
	}
	in := m.inputs(t)
	f := replayFrozen()
	f.Rules = in.frozen.Rules
	f.ManifestMember = Member{Size: 7, SHA256: hexDigest("freeze manifest")}
	active := in.frozen.Baseline.Active
	f.Baseline.Active.Report, f.Baseline.Active.Golden, f.Baseline.Active.Dump = active.Report, active.Golden, active.Dump
	for name, inputs := range in.frozen.Baseline.Pools {
		f.Baseline.Pools[name] = inputs
	}
	original := func(rel, name string) FrozenEvidence {
		report, compared := m.release(t, rel, name)
		return FrozenEvidence{Cases: compared.Cases, Report: &report, ReportRaw: compared.Report, Golden: compared.Golden,
			Controls: outcomeControls(), RetrievalRecipe: json.RawMessage(`{"version":2}`), LexicalRuntime: poolRuntime}
	}
	f.Evidence = map[string]FrozenEvidence{activeRel: original(activeRel, "signed"), twoRel: original(twoRel, "two")}
	cache, err := NewPinnedQueryCache(t.Context(), denseBytes(t), validVectorSource())
	require.NoError(t, err)
	r := &runFixture{frozen: f, cache: cache, fail: map[string]error{}, engines: map[string]retentionEngine{}, pools: map[string]PoolSnapshot{}, scores: map[string]retentionEngine{}, parity: map[string]GateResult{}, lookups: map[string][]string{}}
	for i, pool := range f.Pools {
		r.pairs = append(r.pairs, BuiltPair{Pool: pool.Name,
			Baseline: BuiltRelease{Role: RoleBaseline, Pool: pool.Name, Run: runBuilt(t, f, pool.Baseline.Rel, in.pools[i].Baseline, nil)},
			Trial:    BuiltRelease{Role: RoleTrial, Pool: pool.Name, Run: runBuilt(t, f, pool.Trial.Rel, in.pools[i].Trial, in.pools[i].Sidecar)}})
	}
	return r
}

func runScores(t *testing.T, release ReplayRelease, engine retentionEngine) []build.CaseResult {
	t.Helper()
	var scored []build.CaseResult
	require.NoError(t, json.Unmarshal(matrixJSON(t, outcomeScores(t, release, engine)), &scored))
	return scored
}

func runBuilt(t *testing.T, f *Frozen, rel string, compared build.ProofComparedRelease, sidecar []byte) build.ProofBuiltRun {
	t.Helper()
	run := sealedRun(t, f, rel)
	run.Report = build.EvaluationReport{}
	require.NoError(t, json.Unmarshal(compared.Report, &run.Report))
	run.ReportRaw, run.Golden, run.Cases, run.Controls, run.Sidecar = compared.Report, compared.Golden, compared.Cases, outcomeControls(), sidecar
	run.RetrievalRecipe, run.LexicalRuntime = json.RawMessage(`{"version":4}`), poolRuntime
	for _, step := range []string{"parse", "relate", "chunk", "embed", "build", "evaluate"} {
		run.Manifests[step] = []byte(step + " " + rel)
	}
	run.Public.Scores = runObservations()
	if run.Entitled != nil {
		run.Entitled.Scores = runObservations()
	}
	artifact := func(raw []byte) build.ProofArtifact {
		member := memberOf(raw)
		return build.ProofArtifact{Size: member.Size, SHA256: member.SHA256}
	}
	run.Artifacts = map[string]build.ProofArtifact{
		builtDump: artifact([]byte("dump " + rel)), builtManifest: artifact([]byte("manifest " + rel)), builtCalibrations: artifact([]byte("calibrations " + rel)),
		builtReport: artifact(compared.Report), builtIdentity: artifact([]byte("identity " + rel)),
	}
	if sidecar != nil {
		run.Artifacts[builtSidecar] = artifact(sidecar)
	}
	return run
}

func runObservations() []build.CalibrationObservation {
	answer, abstain := .8, .2
	return []build.CalibrationObservation{
		{CaseID: "free-a", Lookup: true}, {CaseID: "free-b", Cosine: &answer},
		{CaseID: "negative-a", Negative: true, Cosine: &abstain}, {CaseID: "negative-b", Negative: true, Cosine: &abstain},
	}
}

func (r *runFixture) call(name string) error {
	r.calls = append(r.calls, name)
	return r.fail[name]
}

func (r *runFixture) collector(t *testing.T) runCollector {
	engineOf := func(set map[string]retentionEngine, rel string, other retentionEngine) retentionEngine {
		if engine, ok := set[rel]; ok {
			return engine
		}
		return other
	}
	return runCollector{
		replay: func(ctx context.Context, release ReplayRelease, runtime map[string]string, use useReplay) error {
			rel := release.Binding.Rel
			if err := r.call("open " + rel); err != nil {
				return err
			}
			replay := ReleaseReplay{Release: release, Vectors: NewVectorLog(rel), Scored: outcomeScores(t, release, engineOf(r.scores, rel, answered))}
			for _, item := range release.Cases {
				if scoredCase(item) && item.ID != "free-a" && !slices.Contains(r.lookups[rel], item.ID) {
					_, err := r.cache.Embed(replay.Vectors.Case(ctx, item), item.Question)
					require.NoError(t, err)
				} else if scoredCase(item) {
					replay.Vectors.Case(ctx, item)
				}
			}
			snapshot, ok := r.pools[rel]
			if !ok {
				snapshot = runSnapshot(release.Versions)
			}
			var err error
			if replay.Pool, err = NewPoolRow(release, runtime, snapshot); err != nil {
				return err
			}
			if err = use(ctx, nil, replay); err != nil {
				return err
			}
			return r.call("close " + rel)
		},
		parity: func(_ context.Context, pool string, cases []build.GoldenCase, two, four ParitySide) (GateResult, error) {
			require.Equal(t, outcomeCases(), cases)
			require.NotNil(t, two.Vectors)
			require.NotNil(t, four.Vectors)
			if gate, ok := r.parity[pool]; ok {
				return gate, r.call("parity " + pool)
			}
			return GateResult{Gate: parityGate, Key: pool, Pass: true}, r.call("parity " + pool)
		},
		retain: func(ctx context.Context, _ evaluate.Searcher, in RetentionInput) ([]RetentionRow, error) {
			if err := r.call("retain " + in.Release); err != nil {
				return nil, err
			}
			return CollectRetention(ctx, engineOf(r.engines, in.Release, runRetained), in)
		},
	}
}

func runRetained(caller, question, mode string) (serve.Response, error) {
	return answered(caller, question, mode)
}

func runSnapshot(versions []VersionKey) PoolSnapshot {
	var codes []string
	for _, version := range versions {
		codes = append(codes, version.Code)
	}
	return poolSnapshotOf(codes...)
}

func (r *runFixture) evidence(t *testing.T) RunEvidence {
	t.Helper()
	evidence, err := r.collector(t).collect(t.Context(), r.frozen, r.pairs)
	require.NoError(t, err)
	return evidence
}

func failedGates(evidence RunEvidence) []GateResult {
	return slices.DeleteFunc(slices.Clone(evidence.Gates), func(g GateResult) bool { return g.Pass })
}

type replayFunc = func(context.Context, ReplayRelease, map[string]string, useReplay) error

var emptyResponse = serve.Response{Abstain: true}

func skipRelease(replay replayFunc, rel string) replayFunc {
	return func(ctx context.Context, release ReplayRelease, runtime map[string]string, use useReplay) error {
		if release.Binding.Rel == rel {
			return nil
		}
		return replay(ctx, release, runtime, use)
	}
}

func repeatRelease(replay replayFunc, rel string) replayFunc {
	return func(ctx context.Context, release ReplayRelease, runtime map[string]string, use useReplay) error {
		if release.Binding.Rel != rel {
			return replay(ctx, release, runtime, use)
		}
		return errors.Join(replay(ctx, release, runtime, use), replay(ctx, release, runtime, use))
	}
}
