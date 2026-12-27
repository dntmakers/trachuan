//go:build frameworksproof

package proof

import (
	"errors"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

var runCalls = []string{
	"open 20990101", "close 20990101", "open 20990102", "close 20990102",
	"open 20990111", "open 20990112", "retain 20990112", "parity base", "close 20990112", "close 20990111",
	"open 20990113", "open 20990114", "retain 20990114", "parity two", "close 20990114", "close 20990113",
}

func TestCollect_ReplaysEachReleaseOnceAndNestsEachPair(t *testing.T) {
	r := newRunFixture(t)
	evidence := r.evidence(t)
	require.Equal(t, runCalls, r.calls)
	require.Equal(t, r.pairs, evidence.Pairs)
	require.Len(t, evidence.Releases, 6)
	require.Len(t, evidence.Pools, 6)
	require.Len(t, evidence.Outcomes, 36)
	require.Len(t, evidence.Vectors, 30)
	require.Len(t, evidence.Comparisons, 5)
	require.Len(t, evidence.Retention, 24)
	require.Empty(t, failedGates(evidence))
	want := [][2]string{
		{"pools", "20990101:20990111"}, {"pools", "20990102:20990113"}, {"pools", "20990111:20990112"}, {"pools", "20990113:20990114"},
		{"pools", "20990111:20990113"}, {"pools", "20990112:20990114"},
		{"replay", "20990101"}, {"replay", "20990102"}, {"replay", "20990111"}, {"replay", "20990112"}, {"replay", "20990113"}, {"replay", "20990114"},
		{"replay", "20990101:20990111"}, {"replay", "20990102:20990113"},
		{"free_only_parity", "base"}, {"free_only_parity", "two"},
		{"comparisons", "20990111:20990112"}, {"comparisons", "20990113:20990114"}, {"comparisons", "20990101:20990112"}, {"comparisons", "20990101:20990114"},
		{"comparisons", "20990112:20990114"}, {"retention", "20990112"}, {"retention", "20990114"},
	}
	var got [][2]string
	for _, gate := range evidence.Gates {
		got = append(got, [2]string{gate.Gate, gate.Key})
	}
	require.Equal(t, want, got)
}

func TestCollect_StopsAtTheFirstError(t *testing.T) {
	for i, name := range runCalls {
		r := newRunFixture(t)
		stop := StepFailure(CodeRestore, errors.New("invented"))
		r.fail[name] = stop
		evidence, err := r.collector(t).collect(t.Context(), r.frozen, r.pairs)
		require.ErrorIs(t, err, stop, name)
		require.Equal(t, CodeRestore, Code(err), name)
		require.Zero(t, evidence, name)
		require.Equal(t, runCalls[:i+1], r.calls, name)
	}
}

func TestCollect_KeepsAFailedGateWithCompleteEvidence(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*runFixture)
		want   []GateResult
	}{
		"pools": {func(r *runFixture) {
			snapshot := poolSnapshotOf("fw-a")
			snapshot.Controls[0].Hash = hexDigest("changed")
			r.pools["20990112"] = snapshot
		}, []GateResult{{Gate: "pools", Key: "20990111:20990112"}, {Gate: "pools", Key: "20990112:20990114"}}},
		"replay": {func(r *runFixture) {
			r.scores["20990101"] = instead("private-free-b", "open", emptyResponse, nil)
		}, []GateResult{{Gate: "replay", Key: "20990101"}, {Gate: "replay", Key: "20990101:20990111"}}},
		"free-only parity": {func(r *runFixture) {
			r.parity["two"] = GateResult{Gate: "free_only_parity", Key: "two", Reason: CodeFreeOnlyParity}
		}, []GateResult{{Gate: "free_only_parity", Key: "two"}}},
		"retention": {func(r *runFixture) {
			r.engines["20990114"] = instead("private-free-a", "filtered", emptyResponse, nil)
		}, []GateResult{{Gate: "retention", Key: "20990114"}}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRunFixture(t)
			tc.change(r)
			evidence := r.evidence(t)
			require.Equal(t, runCalls, r.calls)
			require.Len(t, evidence.Outcomes, 36)
			require.Len(t, evidence.Retention, 24)
			require.Len(t, evidence.Gates, 23)
			got := failedGates(evidence)
			for i := range got {
				require.NotEmpty(t, got[i].Reason)
				got[i].Reason = ""
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestCollect_KeepsAFailedComparison(t *testing.T) {
	lost := instead("private-free-b", "open", emptyResponse, nil)
	r := newRunFixture(t, func(m *matrixFixture) {
		scored := m.scored
		m.scored = func(rel string, cases []build.GoldenCase) []build.CaseResult {
			if rel != m.rel("two", "trial") {
				return scored(rel, cases)
			}
			return runScores(t, ReplayRelease{Binding: ReleaseBinding{Rel: rel}, Cases: cases, Controls: outcomeControls()}, lost)
		}
	})
	r.scores["20990114"], r.engines["20990114"], r.parity["two"] = lost, lost, failedParity
	got := failedGates(r.evidence(t))
	require.Contains(t, got, failedParity)
	compared := slices.DeleteFunc(got, func(g GateResult) bool { return g == failedParity })
	require.NotEmpty(t, compared)
	for _, gate := range compared {
		require.Equal(t, "comparisons", gate.Gate)
		require.Contains(t, gate.Key, "20990114")
		require.NotEmpty(t, gate.Reason)
	}
}

func TestCollect_RefusesIncompleteRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*runFixture)
		code   string
		calls  int
	}{
		"another trial runtime": {func(r *runFixture) {
			r.pairs[1].Trial.Run.LexicalRuntime = map[string]string{"go": "go1.27.4", "golang.org/x/text": "v0.40.0"}
		}, CodeBuild, 0},
		"no runtime": {func(r *runFixture) {
			r.pairs[0].Baseline.Run.LexicalRuntime = nil
		}, CodeBuild, 0},
		"missing pair": {func(r *runFixture) { r.pairs = r.pairs[:1] }, CodeInternal, 0},
		"parity of another pool": {func(r *runFixture) {
			r.parity["two"] = GateResult{Gate: "free_only_parity", Key: "base", Pass: true}
		}, CodeEvidence, len(runCalls)},
		"parity without a reason": {func(r *runFixture) {
			r.parity["two"] = GateResult{Gate: "free_only_parity", Key: "two"}
		}, CodeEvidence, len(runCalls)},
		"unscored baseline report": {func(r *runFixture) { r.pairs[0].Baseline.Run.ReportRaw = []byte("{}") }, CodeEvidence, len(runCalls)},
		"unscored trial sidecar":   {func(r *runFixture) { r.pairs[0].Trial.Run.Sidecar = []byte("{}") }, CodeEvidence, len(runCalls)},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRunFixture(t)
			tc.change(r)
			evidence, err := r.collector(t).collect(t.Context(), r.frozen, r.pairs)
			require.Equal(t, tc.code, Code(err))
			require.Zero(t, evidence)
			require.Len(t, r.calls, tc.calls)
		})
	}
	t.Run("release never used", func(t *testing.T) {
		r := newRunFixture(t)
		c := r.collector(t)
		c.replay = skipRelease(c.replay, "20990102")
		evidence, err := c.collect(t.Context(), r.frozen, r.pairs)
		require.Equal(t, CodeInternal, Code(err))
		require.Zero(t, evidence)
	})
	t.Run("release used twice", func(t *testing.T) {
		r := newRunFixture(t)
		c := r.collector(t)
		c.replay = repeatRelease(c.replay, "20990102")
		evidence, err := c.collect(t.Context(), r.frozen, r.pairs)
		require.Equal(t, CodeInternal, Code(err))
		require.Zero(t, evidence)
	})
}
