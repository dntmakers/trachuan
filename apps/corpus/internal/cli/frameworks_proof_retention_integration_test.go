//go:build integration && frameworksproof

package cli

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

type retentionSearch func(context.Context) error

func (s retentionSearch) Search(ctx context.Context, _ serve.Request, _ serve.Caller) (serve.Response, error) {
	return serve.Response{}, s(ctx)
}

func TestProofDatabase_RetentionSearchFailuresKeepTheirCode(t *testing.T) {
	f := newProofRoundTrip(t)
	f.build(t)
	c := build.GoldenCase{ID: "p", Question: "needle", Code: "fw-beta", Version: "1", Target: "fw:fw-beta:1#A", Access: "free", Adjudication: "accepted"}
	ranks := map[string]build.CaseOutcome{"open": {Rank: 1}, "filtered": {Rank: 1}}
	in := proof.RetentionInput{
		Release: f.release, Report: build.EvaluationReport{Release: f.release}, Cases: []build.GoldenCase{c},
		Scored: []build.CaseResult{{
			ID: c.ID, Code: c.Code, Version: c.Version, Target: c.Target, Access: c.Access, Adjudication: c.Adjudication,
			CaseSets: map[string]map[string]build.CaseOutcome{"public": ranks, "licensed": ranks},
		}},
	}
	names, coverage := build.InvariantCallers([]string{"fw-alpha", "fw-gamma"})
	in.Report.Invariant.MixedCoverage = coverage
	for _, name := range names {
		in.Report.Invariant.Callers = append(in.Report.Invariant.Callers, build.InvariantCaller{Caller: name})
	}
	collect := func(ctx context.Context, search retentionSearch) ([]proof.RetentionRow, error) {
		var rows []proof.RetentionRow
		err := f.database.Restore(ctx, f.release, f.dump, func(ctx context.Context, _ proof.RestoredDatabase) error {
			var err error
			rows, err = proof.CollectRetention(ctx, search, in)
			return err
		})
		return rows, err
	}

	rows, err := collect(t.Context(), func(context.Context) error { return serve.ErrInvalidRequest })
	require.NoError(t, err)
	require.Len(t, rows, 6)
	for _, row := range rows {
		require.Equal(t, row.Caller == "full", row.Pass)
		require.Equal(t, row.Caller != "full", row.Error)
	}

	rows, err = collect(t.Context(), func(context.Context) error { return serve.ErrUnavailable })
	require.Equal(t, proof.CodeRestore, proof.Code(err))
	require.ErrorIs(t, err, serve.ErrUnavailable)
	require.Nil(t, rows)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rows, err = collect(ctx, func(context.Context) error { cancel(); return serve.ErrInvalidRequest })
	require.Equal(t, proof.CodeCancelled, proof.Code(err))
	require.Nil(t, rows)
	f.requireClean(t)
}
