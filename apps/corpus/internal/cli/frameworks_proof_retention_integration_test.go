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
	collected := 0
	collect := func(ctx context.Context, search retentionSearch, after func(context.Context, proof.RestoredDatabase)) ([]proof.RetentionRow, error) {
		var rows []proof.RetentionRow
		err := f.database.Restore(ctx, f.release, f.dump, func(ctx context.Context, db proof.RestoredDatabase) error {
			var err error
			rows, err = proof.CollectRetention(ctx, search, in)
			collected = len(rows)
			after(ctx, db)
			return err
		})
		if err != nil {
			return nil, err
		}
		return rows, nil
	}

	nothing := func(context.Context, proof.RestoredDatabase) {}

	rows, err := collect(t.Context(), func(context.Context) error { return serve.ErrInvalidRequest }, nothing)
	require.NoError(t, err)
	require.Len(t, rows, 6)
	for _, row := range rows {
		require.Equal(t, row.Caller == "full", row.Pass)
		require.Equal(t, row.Caller != "full", row.Error)
	}

	rows, err = collect(t.Context(), func(context.Context) error { return serve.ErrUnavailable }, nothing)
	require.Equal(t, proof.CodeRestore, proof.Code(err))
	require.ErrorIs(t, err, serve.ErrUnavailable)
	require.Nil(t, rows)

	rows, err = collect(t.Context(), func(context.Context) error { return serve.ErrInvalidRequest }, func(ctx context.Context, db proof.RestoredDatabase) {
		engine, closeEngine, openErr := db.OpenEngine(ctx)
		require.NoError(t, openErr)
		closeEngine()
		_, searchErr := engine.Search(ctx, serve.Request{Query: "needle", Limit: 8}, serve.Caller{Readable: func(string, string) bool { return true }})
		require.Error(t, searchErr)
	})
	require.Equal(t, 6, collected)
	require.Equal(t, proof.CodeRestore, proof.Code(err))
	require.Nil(t, rows)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rows, err = collect(ctx, func(context.Context) error { cancel(); return serve.ErrInvalidRequest }, nothing)
	require.Equal(t, proof.CodeCancelled, proof.Code(err))
	require.Nil(t, rows)
	f.requireClean(t)
}
