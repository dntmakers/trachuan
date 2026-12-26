//go:build frameworksproof

package proof

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
)

type RetentionInput struct {
	Release string
	Report  build.EvaluationReport
	Cases   []build.GoldenCase
	Scored  []build.CaseResult
}

func CollectRetention(ctx context.Context, e evaluate.Searcher, in RetentionInput) ([]RetentionRow, error) {
	mixed, err := in.mixedCallers()
	if err != nil {
		return nil, err
	}
	results, err := evaluate.ProofRetention(ctx, e, in.Cases, in.Scored, mixed)
	if err != nil {
		return nil, retentionFailure(ctx, err)
	}
	return retentionRows(in.Release, results), nil
}

func (in RetentionInput) expectedRows() ([]RetentionRow, error) {
	mixed, err := in.mixedCallers()
	if err != nil {
		return nil, err
	}
	results, err := evaluate.RetentionRoster(in.Cases, in.Scored, mixed)
	if err != nil {
		return nil, fail(CodeEvidence, err)
	}
	return retentionRows(in.Release, results), nil
}

func (in RetentionInput) mixedCallers() ([]string, error) {
	if in.Release == "" || in.Report.Release != in.Release {
		return nil, fail(CodeBinding, errors.New("retention report does not match the release"))
	}
	callers := []string{}
	for _, caller := range in.Report.Invariant.Callers {
		callers = append(callers, caller.Caller)
	}
	incomplete := fail(CodeEvidence, errors.New("incomplete invariant callers"))
	if len(callers) == 0 {
		return nil, incomplete
	}
	mixed := callers[1:]
	names, coverage := build.InvariantCallers(mixed)
	if !slices.Equal(names, callers) || coverage != in.Report.Invariant.MixedCoverage {
		return nil, incomplete
	}
	if slices.Contains(mixed, callers[0]) || slices.Contains(mixed, evaluate.RetentionFullCaller) {
		return nil, fail(CodeEvidence, errors.New("mixed caller uses a reserved name"))
	}
	return mixed, nil
}

func retentionFailure(ctx context.Context, err error) error {
	if errors.Is(err, evaluate.ErrRetentionRoster) {
		return fail(CodeEvidence, err)
	}
	return restoredFailure(ctx, err)
}

func retentionRows(release string, results []evaluate.RetentionResult) []RetentionRow {
	rows := make([]RetentionRow, 0, len(results))
	for _, result := range results {
		rows = append(rows, retentionRow(release, result))
	}
	slices.SortFunc(rows, func(a, b RetentionRow) int { return cmp.Compare(a.key(), b.key()) })
	return rows
}
