//go:build frameworksproof

package proof

import (
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

type retentionEngine func(caller, question, mode string) (serve.Response, error)

func (e retentionEngine) Search(_ context.Context, req serve.Request, c serve.Caller) (serve.Response, error) {
	caller := ""
	for _, code := range []string{"fw-b", "fw-c"} {
		if c.Readable(code, "licensed") {
			caller += code
		}
	}
	mode := "open"
	if len(req.Filters) > 0 {
		mode = "filtered"
	}
	return e(caller, req.Query, mode)
}

func retained(string, string, string) (serve.Response, error) {
	return serve.Response{Hits: []serve.Hit{{Handle: "fw:fw-a:1#A"}, {Handle: "fw:fw-a:1#B"}}}, nil
}

func retentionInput(rel string, callers ...string) RetentionInput {
	in := RetentionInput{Release: rel, Report: build.EvaluationReport{Release: rel}, Cases: matrixCases()}
	names, coverage := build.InvariantCallers(callers)
	in.Report.Invariant.MixedCoverage = coverage
	for _, name := range names {
		in.Report.Invariant.Callers = append(in.Report.Invariant.Callers, build.InvariantCaller{Caller: name})
	}
	for i, c := range in.Cases {
		in.Cases[i].Question = "private-" + c.ID
		scored := build.CaseResult{ID: c.ID, Adjudication: c.Adjudication, Target: c.Target, Code: c.Code, Version: c.Version, Access: c.Access, Negative: c.Negative, CaseSets: map[string]map[string]build.CaseOutcome{}}
		rank := 1
		if c.ID == "free-b" {
			rank = 2
		}
		for set := range matrixCallers {
			scored.CaseSets[set] = map[string]build.CaseOutcome{"open": {Rank: rank}, "filtered": {Rank: rank}}
		}
		in.Scored = append(in.Scored, scored)
	}
	return in
}

func (in RetentionInput) score(id, set, mode string, outcome build.CaseOutcome) {
	for _, scored := range in.Scored {
		if scored.ID == id {
			scored.CaseSets[set][mode] = outcome
		}
	}
}

func TestCollectRetention_RecordsTheWholeGrid(t *testing.T) {
	in := retentionInput("20990112", "fw-b", "fw-c")
	rows, err := CollectRetention(t.Context(), retentionEngine(func(caller, question, mode string) (serve.Response, error) {
		if caller == "fw-c" && question == "private-free-b" && mode == "filtered" {
			return serve.Response{}, nil
		}
		return retained(caller, question, mode)
	}), in)
	require.NoError(t, err)
	want := []RetentionRow{}
	for _, c := range []struct {
		id, target string
		rank       int
	}{{"free-a", "fw:fw-a:1#A", 1}, {"free-b", "fw:fw-a:1#B", 2}} {
		for _, mode := range []string{"filtered", "open"} {
			for _, caller := range []string{"full", "fw-b", "fw-c"} {
				row := RetentionRow{Version: 1, Release: "20990112", CaseID: c.id, Target: c.target, Mode: mode, Caller: caller, FreeRank: c.rank, Rank: c.rank, Pass: true}
				if c.id == "free-b" && mode == "filtered" && caller == "fw-c" {
					row.Rank, row.Pass, row.Reason = 0, false, CodeRetention
				}
				want = append(want, row)
			}
		}
	}
	require.Equal(t, want, rows)
	raw, err := EncodeRetention(rows)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private-")
}

func TestCollectRetention_OneLicensedCodeNeedsOnlyFull(t *testing.T) {
	in := retentionInput("20990112", "fw-b")
	in.score("free-a", "licensed", "open", matrixMiss)
	rows, err := CollectRetention(t.Context(), retentionEngine(func(string, string, string) (serve.Response, error) {
		return serve.Response{}, serve.ErrUnavailable
	}), in)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	for _, row := range rows {
		require.Equal(t, "full", row.Caller)
		lost := row.CaseID == "free-a" && row.Mode == "open"
		require.Equal(t, !lost, row.Pass)
		require.Equal(t, lost, row.Reason == CodeRetention)
	}
}

func TestCollectRetention_ReturnsNoRowsOnError(t *testing.T) {
	unavailable := retentionEngine(func(string, string, string) (serve.Response, error) { return serve.Response{}, serve.ErrUnavailable })
	rows, err := CollectRetention(t.Context(), unavailable, retentionInput("20990112", "fw-b", "fw-c"))
	require.ErrorIs(t, err, serve.ErrUnavailable)
	require.Equal(t, CodeRestore, Code(err))
	require.Nil(t, rows)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := retentionEngine(func(string, string, string) (serve.Response, error) {
		cancel()
		return serve.Response{}, serve.ErrUnavailable
	})
	rows, err = CollectRetention(ctx, stopped, retentionInput("20990112", "fw-b", "fw-c"))
	require.ErrorIs(t, err, serve.ErrUnavailable)
	require.Equal(t, CodeCancelled, Code(err))
	require.Nil(t, rows)
	for _, tc := range retentionInputEdits() {
		t.Run(tc.name, func(t *testing.T) {
			in := retentionInput("20990112", "fw-b", "fw-c")
			tc.edit(&in)
			rows, err := CollectRetention(t.Context(), retentionEngine(retained), in)
			require.Equal(t, tc.code, Code(err))
			require.Nil(t, rows)
		})
	}
}

type retentionInputEdit struct {
	name, code string
	edit       func(*RetentionInput)
}

func retentionInputEdits() []retentionInputEdit {
	return []retentionInputEdit{
		{"other report", CodeBinding, func(in *RetentionInput) { in.Report.Release = "20990113" }},
		{"no release", CodeBinding, func(in *RetentionInput) { in.Release, in.Report.Release = "", "" }},
		{"no callers", CodeEvidence, func(in *RetentionInput) { in.Report.Invariant.Callers = nil }},
		{"no free-only caller", CodeEvidence, func(in *RetentionInput) { in.Report.Invariant.Callers = in.Report.Invariant.Callers[1:] }},
		{"one mixed caller", CodeEvidence, func(in *RetentionInput) { in.Report.Invariant.Callers = in.Report.Invariant.Callers[:2] }},
		{"mixed callers left out", CodeEvidence, func(in *RetentionInput) { in.Report.Invariant.Callers = in.Report.Invariant.Callers[:1] }},
		{"callers out of order", CodeEvidence, func(in *RetentionInput) {
			callers := in.Report.Invariant.Callers
			callers[1], callers[2] = callers[2], callers[1]
		}},
		{"other first caller", CodeEvidence, func(in *RetentionInput) { in.Report.Invariant.Callers[0].Caller = "full" }},
		{"licensed code named full", CodeEvidence, func(in *RetentionInput) { *in = retentionInput(in.Release, "full", "fw-b") }},
		{"licensed code named free-only", CodeEvidence, func(in *RetentionInput) { *in = retentionInput(in.Release, "free-only", "fw-b") }},
		{"repeated caller", CodeEvidence, func(in *RetentionInput) { in.Report.Invariant.Callers[2] = in.Report.Invariant.Callers[1] }},
		{"coverage", CodeEvidence, func(in *RetentionInput) { in.Report.Invariant.MixedCoverage = "not_applicable" }},
		{"missing outcome", CodeEvidence, func(in *RetentionInput) { in.Scored = in.Scored[1:] }},
		{"missing mode", CodeEvidence, func(in *RetentionInput) { delete(in.Scored[0].CaseSets["public"], "open") }},
	}
}
