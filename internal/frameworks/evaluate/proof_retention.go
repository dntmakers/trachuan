//go:build frameworksproof

package evaluate

import (
	"context"
	"errors"
)

const RetentionFullCaller = "full"

var ErrRetentionRoster = errors.New("retention roster mismatch")

type RetentionResult struct {
	CaseID, Target, Mode, Caller string
	FreeRank, Rank               int
	FreeError, Error, Pass       bool
}

func (r RetentionResult) Settle(rank int, failed bool) (RetentionResult, bool) {
	r.Rank, r.Error = rank, failed
	r.Pass = !failed && !r.FreeError && (rank > 0 || r.FreeRank == 0)
	return r, validRetentionRank(rank, failed)
}

func validRetentionRank(rank int, failed bool) bool {
	return rank == 0 || rank > 0 && rank <= 8 && !failed
}

func RetentionRoster(cases []GoldenCase, scored []CaseResult, mixed []string) ([]RetentionResult, error) {
	if len(cases) != len(scored) {
		return nil, ErrRetentionRoster
	}
	var roster []RetentionResult
	for i, c := range cases {
		s := scored[i]
		if s.ID != c.ID || s.Adjudication != c.Adjudication || s.Target != c.Target || s.Code != c.Code || s.Version != c.Version || s.Access != c.Access || s.Negative != c.Negative {
			return nil, ErrRetentionRoster
		}
		if !retainsFreeHit(c) {
			continue
		}
		for _, mode := range retentionModes() {
			free, freeScored := s.CaseSets["public"][mode]
			full, fullScored := s.CaseSets["licensed"][mode]
			result := RetentionResult{CaseID: c.ID, Target: c.Target, Mode: mode, Caller: RetentionFullCaller, FreeRank: free.Rank, FreeError: free.Error}
			settled, valid := result.Settle(full.Rank, full.Error)
			if !freeScored || !fullScored || !valid || !validRetentionRank(free.Rank, free.Error) {
				return nil, ErrRetentionRoster
			}
			roster = append(roster, settled)
			for _, caller := range mixed {
				result.Caller = caller
				roster = append(roster, result)
			}
		}
	}
	if len(roster) == 0 {
		return nil, ErrRetentionRoster
	}
	return roster, nil
}

func ProofRetention(ctx context.Context, e Searcher, cases []GoldenCase, scored []CaseResult, mixed []string) ([]RetentionResult, error) {
	roster, err := RetentionRoster(cases, scored, mixed)
	if err != nil {
		return nil, err
	}
	byID := map[string]GoldenCase{}
	for _, c := range cases {
		byID[c.ID] = c
	}
	for i, result := range roster {
		if result.Caller == RetentionFullCaller {
			continue
		}
		rank, searchErr := retentionRank(ctx, e, byID[result.CaseID], result.Mode, mixedCaller(result.Caller))
		if searchErr != nil && !ProofSearchOutcome(ctx, searchErr) {
			return nil, searchErr
		}
		roster[i], _ = result.Settle(rank, searchErr != nil)
	}
	return roster, nil
}
