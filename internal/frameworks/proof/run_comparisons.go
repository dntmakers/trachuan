//go:build frameworksproof

package proof

import (
	"cmp"
	"errors"
	"reflect"
	"slices"

	"danny.vn/trachuan/internal/frameworks/build"
)

const (
	signedToTrial        = "signed_to_trial"
	trialInclusion       = "trial_inclusion"
	localBaselineToTrial = "local_baseline_to_trial"
)

type ComparisonPool struct {
	Name     string
	Baseline build.ProofComparedRelease
	Trial    build.ProofComparedRelease
	Sidecar  []byte
}

type comparisonPair struct{ kind, before, after string }

func CompareReleases(f *Frozen, signed build.ProofComparedRelease, pools []ComparisonPool) ([]ComparisonRow, error) {
	pairs, err := comparisonPairs(f)
	if err != nil {
		return nil, err
	}
	releases, sidecars, err := bindComparisonPools(f, pools)
	if err != nil {
		return nil, err
	}
	rows := make([]ComparisonRow, 0, len(pairs))
	for _, pair := range pairs {
		var compared build.ProofComparison
		if pair.kind == signedToTrial {
			compared, err = build.CompareProofSigned(signed, releases[pair.after], sidecars[pair.after])
		} else {
			compared, err = build.CompareProofLocal(releases[pair.before], releases[pair.after])
		}
		if err != nil {
			return nil, err
		}
		row, rowErr := comparisonRow(f, pair, compared)
		if rowErr != nil {
			return nil, rowErr
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b ComparisonRow) int { return cmp.Compare(a.key(), b.key()) })
	return rows, nil
}

func comparisonPairs(f *Frozen) ([]comparisonPair, error) {
	if f == nil {
		return nil, errNoFreeze
	}
	if !slices.Equal(f.Rules.Comparisons, []string{signedToTrial, trialInclusion, localBaselineToTrial}) {
		return nil, fail(CodeBinding, errors.New("unsupported frozen comparison rules"))
	}
	var local, inclusions, signed []comparisonPair
	for _, pool := range f.Pools {
		local = append(local, comparisonPair{localBaselineToTrial, pool.Baseline.Rel, pool.Trial.Rel})
		signed = append(signed, comparisonPair{signedToTrial, f.Baseline.Active.Rel, pool.Trial.Rel})
		for _, larger := range f.Pools {
			if strictSubset(pool.Versions, larger.Versions) {
				inclusions = append(inclusions, comparisonPair{trialInclusion, pool.Trial.Rel, larger.Trial.Rel})
			}
		}
	}
	return slices.Concat(local, inclusions, signed), nil
}

func bindComparisonPools(f *Frozen, pools []ComparisonPool) (map[string]build.ProofComparedRelease, map[string][]byte, error) {
	mismatch := fail(CodeBinding, errors.New("comparison pool mismatch"))
	if len(pools) != len(f.Pools) {
		return nil, nil, mismatch
	}
	releases, sidecars := map[string]build.ProofComparedRelease{}, map[string][]byte{}
	for _, frozen := range f.Pools {
		i := slices.IndexFunc(pools, func(p ComparisonPool) bool { return p.Name == frozen.Name })
		if i < 0 {
			return nil, nil, mismatch
		}
		inputs := f.Baseline.Pools[frozen.Name]
		for _, release := range []build.ProofComparedRelease{pools[i].Baseline, pools[i].Trial} {
			if build.RecipeSHA256(release.Cases) != inputs.MappedCasesSHA256 || !reflect.DeepEqual(build.CountGoldenCases(release.Cases), inputs.CaseCounts) {
				return nil, nil, mismatch
			}
		}
		releases[frozen.Baseline.Rel], releases[frozen.Trial.Rel] = pools[i].Baseline, pools[i].Trial
		sidecars[frozen.Trial.Rel] = pools[i].Sidecar
	}
	return releases, sidecars, nil
}

func comparisonRow(f *Frozen, pair comparisonPair, compared build.ProofComparison) (ComparisonRow, error) {
	row := ComparisonRow{
		Version:      1,
		Kind:         pair.kind,
		Before:       ComparisonSide(compared.Before),
		After:        ComparisonSide(compared.After),
		PreviousDiff: compared.Diff,
		Abstention:   compared.Abstention,
		Filter:       compared.Filter,
		Changes:      compared.Changes,
	}
	if row.Before.Release != pair.before || row.After.Release != pair.after {
		return ComparisonRow{}, fail(CodeBinding, errors.New("compared release mismatch"))
	}
	for _, side := range []ComparisonSide{row.Before, row.After} {
		if err := checkComparisonSide(f, side); err != nil {
			return ComparisonRow{}, err
		}
	}
	reason, err := comparisonReason(row)
	if err != nil {
		return ComparisonRow{}, err
	}
	row.Pass, row.Reason = reason == "", reason
	return row, nil
}

func checkComparisonSide(f *Frozen, side ComparisonSide) error {
	mismatch := fail(CodeBinding, errors.New("comparison side mismatch"))
	for _, digest := range []string{side.RecipeSHA256, side.DumpSHA256, side.CaseFileSHA256, side.ReportSHA256} {
		if !isHex64(digest) {
			return mismatch
		}
	}
	active := f.Baseline.Active
	if side.Release == active.Rel {
		if side.DumpSHA256 != active.Dump.SHA256 || side.CaseFileSHA256 != active.Golden.SHA256 || side.ReportSHA256 != active.Report.SHA256 || !side.QualityPass {
			return mismatch
		}
		return nil
	}
	for _, pool := range f.Pools {
		if side.Release == pool.Baseline.Rel || side.Release == pool.Trial.Rel {
			if side.CaseFileSHA256 != f.Baseline.Pools[pool.Name].Golden.SHA256 {
				return mismatch
			}
			return nil
		}
	}
	return mismatch
}
