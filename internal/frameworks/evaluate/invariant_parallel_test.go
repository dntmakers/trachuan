package evaluate

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type invariantParallelEngine struct{ Engine }

func (invariantParallelEngine) CorpusStatus(context.Context, serve.StatusRequest, serve.Caller) (serve.StatusResponse, error) {
	return serve.StatusResponse{}, nil
}
func (invariantParallelEngine) QualityGaps(context.Context, serve.GapsRequest, serve.Caller) (serve.GapsResponse, error) {
	return serve.GapsResponse{}, nil
}
func (invariantParallelEngine) CalibrationRecipeHash() string { return "fixture" }

func TestInvariantConcurrency_GOMAXPROCS(t *testing.T) {
	original := runtime.GOMAXPROCS(0)
	t.Cleanup(func() { runtime.GOMAXPROCS(original) })
	for _, tc := range []struct{ procs, want int }{{1, 1}, {2, 1}, {3, 1}, {4, 2}, {9, 4}} {
		runtime.GOMAXPROCS(tc.procs)
		require.Equal(t, tc.want, InvariantConcurrency())
	}
}

func TestInvariant_ParallelMatchesSequential(t *testing.T) {
	ctx := context.Background()
	req := workloadRequest()
	counts := &workloadCounts{}
	cache := NewQueryCache(workloadQuery{counts})
	copies := workloadCopies(counts, cache, req.Cases)
	base, closeBase, err := copies.open(ctx, nil, nil)
	require.NoError(t, err)
	defer closeBase()
	status, err := base.CorpusStatus(ctx, serve.StatusRequest{}, fullCaller())
	require.NoError(t, err)
	got := checkInvariant(ctx, req, base, copies, nil, status, 2)
	want := InvariantResult{Pass: true, MixedCoverage: "evaluated", Callers: []InvariantCaller{}}
	for i, name := range []string{"free-only", "fw-alpha", "fw-gamma"} {
		caller := freeCaller()
		if name != "free-only" {
			caller = serve.Caller{Readable: func(code, access string) bool { return access == "free" || code == name }}
		}
		result := runCallerInvariant(ctx, req, base, copies, nil, caller, name, i, 2)
		want.Callers = append(want.Callers, result)
		want.Pass = want.Pass && result.Pass
	}
	require.Equal(t, want, got)
}

func TestInvariant_CancellationWaitsForCallers(t *testing.T) {
	previous := runtime.GOMAXPROCS(4)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	guard := testwait.Context(t, context.Background())
	ctx, cancel := context.WithCancel(guard)
	entered := make(chan struct{}, 2)
	exited := make(chan struct{}, 3)
	copies := invariantCopies{restore: func(ctx context.Context, _ build.DatabaseRequest, _ string, _ bool, _ func(context.Context, *pgx.Conn) error) error {
		entered <- struct{}{}
		<-ctx.Done()
		exited <- struct{}{}
		return ctx.Err()
	}}
	status := serve.StatusResponse{Versions: map[string]serve.VersionStatus{"fw:z:1": {Access: "licensed"}, "fw:a:1": {Access: "licensed"}}}
	done := make(chan InvariantResult, 1)
	go func() {
		done <- checkInvariant(ctx, EvaluationRequest{}, invariantParallelEngine{}, copies, nil, status, 2)
	}()
	for range 2 {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("callers did not enter restore")
		}
	}
	cancel()
	select {
	case result := <-done:
		require.False(t, result.Pass)
		require.Len(t, result.Callers, 3)
		require.GreaterOrEqual(t, len(exited), 2)
	case <-guard.Done():
		t.Fatal("callers did not stop")
	}
}

func TestInvariant_CallersOverlapAndKeepOrder(t *testing.T) {
	previous := runtime.GOMAXPROCS(4)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	ctx := testwait.Context(t, context.Background())
	entered := make(chan string, 3)
	release := make(chan struct{})
	var active, peak atomic.Int32
	copies := invariantCopies{restore: func(ctx context.Context, _ build.DatabaseRequest, suffix string, _ bool, _ func(context.Context, *pgx.Conn) error) error {
		current := active.Add(1)
		defer active.Add(-1)
		for {
			old := peak.Load()
			if current <= old || peak.CompareAndSwap(old, current) {
				break
			}
		}
		entered <- suffix
		select {
		case <-release:
			return errors.New(suffix)
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	status := serve.StatusResponse{Versions: map[string]serve.VersionStatus{"fw:z:1": {Access: "licensed"}, "fw:a:1": {Access: "licensed"}}}
	done := make(chan InvariantResult, 1)
	go func() {
		done <- checkInvariant(ctx, EvaluationRequest{}, invariantParallelEngine{}, copies, nil, status, 2)
	}()
	for range 2 {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("callers did not overlap")
		}
	}
	close(release)
	var result InvariantResult
	select {
	case result = <-done:
	case <-ctx.Done():
		t.Fatal("callers did not finish")
	}
	require.EqualValues(t, 2, peak.Load())
	require.False(t, result.Pass)
	require.Equal(t, "evaluated", result.MixedCoverage)
	require.Len(t, result.Callers, 3)
	for i, name := range []string{"free-only", "a", "z"} {
		require.Equal(t, failedInvariant(name, "restore_mutate_or_cleanup", errors.New(mutationSuffix(i))), result.Callers[i])
	}
}
