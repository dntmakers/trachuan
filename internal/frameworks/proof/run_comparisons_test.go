//go:build frameworksproof

package proof

import (
	"bytes"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

func TestCompareReleases_DerivesEveryPair(t *testing.T) {
	for _, tc := range []struct {
		pools []string
		want  []string
	}{
		{[]string{"base", "two", "eight"}, []string{
			"local_baseline_to_trial 20990111 20990112", "local_baseline_to_trial 20990113 20990114", "local_baseline_to_trial 20990115 20990116",
			"signed_to_trial 20990101 20990112", "signed_to_trial 20990101 20990114", "signed_to_trial 20990101 20990116",
			"trial_inclusion 20990112 20990114", "trial_inclusion 20990112 20990116", "trial_inclusion 20990114 20990116",
		}},
		{[]string{"base", "two", "eight", "ten"}, []string{
			"local_baseline_to_trial 20990111 20990112", "local_baseline_to_trial 20990113 20990114", "local_baseline_to_trial 20990115 20990116", "local_baseline_to_trial 20990117 20990118",
			"signed_to_trial 20990101 20990112", "signed_to_trial 20990101 20990114", "signed_to_trial 20990101 20990116", "signed_to_trial 20990101 20990118",
			"trial_inclusion 20990112 20990114", "trial_inclusion 20990112 20990116", "trial_inclusion 20990112 20990118", "trial_inclusion 20990114 20990116", "trial_inclusion 20990114 20990118", "trial_inclusion 20990116 20990118",
		}},
	} {
		in := newMatrix(tc.pools...).inputs(t)
		rows := in.compare(t)
		names := []string{}
		for _, row := range rows {
			names = append(names, rowName(row))
			require.True(t, row.Pass, rowName(row))
			require.Empty(t, row.Reason)
			require.Equal(t, 1, row.Version)
			require.Contains(t, in.pins, row.Before)
			require.Contains(t, in.pins, row.After)
		}
		require.Equal(t, tc.want, names)
		want, err := EncodeComparisons(rows)
		require.NoError(t, err)
		require.NotContains(t, string(want), "private-")
		slices.Reverse(in.pools)
		slices.Reverse(in.frozen.Pools)
		got, err := EncodeComparisons(in.compare(t))
		require.NoError(t, err)
		require.Equal(t, string(want), string(got))
	}
}

func TestCompareReleases_KeepsEveryRowOnGateFailure(t *testing.T) {
	const (
		localBase, localTwo, localEight    = "local_baseline_to_trial 20990111 20990112", "local_baseline_to_trial 20990113 20990114", "local_baseline_to_trial 20990115 20990116"
		signedBase, signedTwo, signedEight = "signed_to_trial 20990101 20990112", "signed_to_trial 20990101 20990114", "signed_to_trial 20990101 20990116"
		baseTwo, baseEight, twoEight       = "trial_inclusion 20990112 20990114", "trial_inclusion 20990112 20990116", "trial_inclusion 20990114 20990116"
		baseline, trial                    = "20990115", "20990116"
	)
	changeQuestion := func(m *matrixFixture) { m.cases["eight"][0].Question = "private-changed" }
	loseRank := func(m *matrixFixture) { m.set(trial, "free-b", "public", "open", matrixMiss) }
	answerNegative := func(m *matrixFixture) { m.set(trial, "negative-a", "licensed", "open", matrixAnswer) }
	loseFiltered := func(rels ...string) func(*matrixFixture) {
		return func(m *matrixFixture) {
			for _, rel := range rels {
				m.set(rel, "licensed-a", "licensed", "filtered", matrixMiss)
			}
		}
	}
	intoEight := func(reason string) map[string]string {
		return map[string]string{localEight: reason, signedEight: reason, baseEight: reason, twoEight: reason}
	}
	for _, tc := range []struct {
		name  string
		edits []func(*matrixFixture)
		want  map[string]string
	}{
		{"rank", []func(*matrixFixture){loseRank}, intoEight(CodePairedRank)},
		{"rank loss beside a gain", []func(*matrixFixture){loseRank, func(m *matrixFixture) {
			m.set(trial, "free-a", "public", "open", build.CaseOutcome{Rank: 1, Abstention: "answered"})
		}}, intoEight(CodePairedRank)},
		{"abstention", []func(*matrixFixture){answerNegative}, intoEight(CodePairedAbstention)},
		{"rank and abstention", []func(*matrixFixture){answerNegative, loseRank}, intoEight(CodePairedRank)},
		{"filter", []func(*matrixFixture){loseFiltered("20990111", "20990112", "20990113", "20990114", baseline, trial)}, map[string]string{
			localBase: CodeFilter, localTwo: CodeFilter, localEight: CodeFilter, baseTwo: CodeFilter, baseEight: CodeFilter, twoEight: CodeFilter,
			signedBase: CodePairedRank, signedTwo: CodePairedRank, signedEight: CodePairedRank,
		}},
		{"filter hidden by the same baseline loss", []func(*matrixFixture){loseFiltered(baseline, trial)}, map[string]string{localEight: CodeFilter, signedEight: CodePairedRank, baseEight: CodePairedRank, twoEight: CodePairedRank}},
		{"abstention and filter", []func(*matrixFixture){loseFiltered(baseline, trial), answerNegative}, map[string]string{localEight: CodePairedAbstention, signedEight: CodePairedRank, baseEight: CodePairedRank, twoEight: CodePairedRank}},
		{"question", []func(*matrixFixture){changeQuestion}, map[string]string{signedEight: CodePairedAbstention, baseEight: CodePairedAbstention, twoEight: CodePairedAbstention}},
		{"question and rank", []func(*matrixFixture){changeQuestion, loseRank}, map[string]string{localEight: CodePairedRank, signedEight: CodePairedAbstention, baseEight: CodePairedAbstention, twoEight: CodePairedAbstention}},
		{"failed local baseline", []func(*matrixFixture){func(m *matrixFixture) { m.outcomes[baseline+" "+matrixFailed] = build.CaseOutcome{} }}, map[string]string{}},
		{"errored local baseline", []func(*matrixFixture){func(m *matrixFixture) {
			m.set("20990113", "free-a", "licensed", "open", build.CaseOutcome{Miss: true, Error: true, Abstention: "error"})
		}}, map[string]string{localTwo: CodePairedRank}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMatrix()
			for _, edit := range tc.edits {
				edit(m)
			}
			in := m.inputs(t)
			rows := in.compare(t)
			require.Len(t, rows, 9)
			for _, row := range rows {
				require.Equal(t, tc.want[rowName(row)], row.Reason, rowName(row))
				require.Equal(t, tc.want[rowName(row)] == "", row.Pass, rowName(row))
				require.Len(t, row.PreviousDiff.CaseSets, 2)
				require.Len(t, row.Filter, 2)
				require.Equal(t, len(row.Changes.Question) == 0, len(row.Abstention.Sets) == 2)
				if row.Before.Release == baseline {
					require.Equal(t, tc.name != "failed local baseline" && row.Filter["licensed"].Pass, row.Before.QualityPass)
				}
			}
			raw, err := EncodeComparisons(rows)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "private-")
			decoded, err := DecodeComparisons(bytes.NewReader(raw), in.frozen, in.pins)
			require.NoError(t, err)
			require.Equal(t, rows, decoded)
		})
	}
}

func TestCompareReleases_RefusesUnboundInputs(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		edit       func(*testing.T, *matrixInputs)
	}{
		{"missing pool", CodeBinding, func(_ *testing.T, in *matrixInputs) { in.pools = in.pools[1:] }},
		{"duplicate pool", CodeBinding, func(_ *testing.T, in *matrixInputs) { in.pools[1] = in.pools[0] }},
		{"extra pool", CodeBinding, func(_ *testing.T, in *matrixInputs) { in.pools = append(in.pools, in.pools[0]) }},
		{"unknown pool", CodeBinding, func(_ *testing.T, in *matrixInputs) { in.pools[1].Name = "other" }},
		{"swapped releases in one pool", CodeBinding, func(_ *testing.T, in *matrixInputs) {
			in.pools[0].Baseline, in.pools[0].Trial = in.pools[0].Trial, in.pools[0].Baseline
		}},
		{"swapped trials", CodeBinding, func(_ *testing.T, in *matrixInputs) {
			in.pools[0].Trial, in.pools[1].Trial = in.pools[1].Trial, in.pools[0].Trial
		}},
		{"frozen CSV", CodeBinding, func(_ *testing.T, in *matrixInputs) {
			inputs := in.frozen.Baseline.Pools["two"]
			inputs.Golden = memberOf([]byte("other"))
			in.frozen.Baseline.Pools["two"] = inputs
		}},
		{"frozen mapped cases", CodeBinding, func(_ *testing.T, in *matrixInputs) {
			inputs := in.frozen.Baseline.Pools["two"]
			inputs.MappedCasesSHA256 = sum([]byte("other"))
			in.frozen.Baseline.Pools["two"] = inputs
		}},
		{"frozen counts", CodeBinding, func(_ *testing.T, in *matrixInputs) {
			inputs := in.frozen.Baseline.Pools["two"]
			inputs.CaseCounts = inputs.CaseCounts[1:]
			in.frozen.Baseline.Pools["two"] = inputs
		}},
		{"signed release", CodeBinding, func(_ *testing.T, in *matrixInputs) { in.frozen.Baseline.Active.Rel = "20990102" }},
		{"signed report", CodeBinding, func(_ *testing.T, in *matrixInputs) { in.frozen.Baseline.Active.Report = memberOf([]byte("other")) }},
		{"signed CSV", CodeBinding, func(_ *testing.T, in *matrixInputs) { in.frozen.Baseline.Active.Golden = memberOf([]byte("other")) }},
		{"signed dump", CodeBinding, func(_ *testing.T, in *matrixInputs) { in.frozen.Baseline.Active.Dump = memberOf([]byte("other")) }},
		{"comparison rules", CodeBinding, func(_ *testing.T, in *matrixInputs) { in.frozen.Rules.Comparisons = in.frozen.Rules.Comparisons[1:] }},
		{"missing recipe digest", CodeEvidence, func(t *testing.T, in *matrixInputs) {
			in.pools[2].Baseline.Report = editJSON(t, in.pools[2].Baseline.Report, func(report map[string]any) { report["recipe_hashes"] = map[string]any{} })
		}},
		{"sidecar", CodeEvidence, func(_ *testing.T, in *matrixInputs) { in.pools[1].Sidecar = []byte(`{}`) }},
		{"local report", CodeEvidence, func(_ *testing.T, in *matrixInputs) { in.pools[1].Baseline.Report = nil }},
		{"stored verdict", CodeEvidence, func(t *testing.T, in *matrixInputs) {
			in.pools[2].Trial.Report = editJSON(t, in.pools[2].Trial.Report, func(report map[string]any) { report["quality_pass"] = false })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := newMatrix().inputs(t)
			tc.edit(t, &in)
			rows, err := CompareReleases(in.frozen, in.signed, in.pools)
			require.Equal(t, tc.code, Code(err))
			require.Nil(t, rows)
		})
	}
}
