//go:build frameworksproof

package cli

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestProofFailures_CodesEveryCause(t *testing.T) {
	plain := errors.New("invented")
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		err  error
		want string
	}{
		{"uncoded", t.Context(), plain, proof.CodeRestore},
		{"coded", t.Context(), proof.ErrProofRuntime, proof.CodeRuntime},
		{"wrapped cleanup", t.Context(), fmt.Errorf("invented: %w", proofdb.ErrCleanup), proof.CodeCleanup},
		{"unsafe path", t.Context(), releaseverify.ErrUnsafePath, proof.CodeUnsafePath},
		{"static check", t.Context(), &build.StaticEvaluationError{}, proof.CodeBuild},
		{"static check with cleanup", t.Context(), errors.Join(&build.StaticEvaluationError{}, proofdb.ErrCleanup), proof.CodeCleanup},
		{"operation deadline", t.Context(), context.DeadlineExceeded, proof.CodeRestore},
		{"tool deadline with cleanup", t.Context(), errors.Join(context.DeadlineExceeded, proofdb.ErrCleanup), proof.CodeCleanup},
		{"tool deadline with binding", t.Context(), errors.Join(context.DeadlineExceeded, proofdb.ErrBinding), proof.CodeBinding},
		{"tool deadline with unsafe path", t.Context(), errors.Join(context.DeadlineExceeded, releaseverify.ErrUnsafePath), proof.CodeUnsafePath},
		{"tool deadline with runtime", t.Context(), errors.Join(proof.ErrProofRuntime, context.DeadlineExceeded), proof.CodeRuntime},
		{"tool deadline with a wrapped cleanup", t.Context(), errors.Join(context.DeadlineExceeded, proof.WithCode(proof.CodeCleanup, plain)), proof.CodeCleanup},
		{"uncoded beside build", t.Context(), errors.Join(proof.WithCode(proof.CodeBuild, plain), plain), proof.CodeRestore},
		{"uncoded beside internal", t.Context(), errors.Join(plain, proof.WithCode(proof.CodeInternal, plain)), proof.CodeRestore},
		{"uncoded beside a static check", t.Context(), errors.Join(&build.StaticEvaluationError{}, plain), proof.CodeRestore},
		{"unknown code", t.Context(), proofUnknownCode{}, proof.CodeRestore},
		{"cancelled run", cancelled, plain, proof.CodeCancelled},
		{"cancelled run with cleanup", cancelled, proofdb.ErrCleanup, proof.CodeCleanup},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := newProofFailures(tc.ctx, proof.CodeRestore).settle(tc.err)
			require.Equal(t, tc.want, proof.Code(got))
			if tc.ctx.Err() == nil {
				require.NotErrorIs(t, got, context.DeadlineExceeded)
			}
			if !errors.Is(tc.err, context.DeadlineExceeded) {
				require.ErrorIs(t, got, tc.err)
			}
		})
	}
	require.NoError(t, newProofFailures(cancelled, proof.CodeRestore).settle(nil))
}

type proofUnknownCode struct{}

func (proofUnknownCode) Error() string     { return "invented" }
func (proofUnknownCode) ProofCode() string { return "invented" }

func TestProofFailures_DeadlineKeepsHiddenSurvivor(t *testing.T) {
	err := newProofFailures(t.Context(), proof.CodeRestore).settle(errors.Join(context.DeadlineExceeded, proofdb.ErrBinding, proofdb.ErrCleanup))
	require.Equal(t, proof.CodeBinding, proof.Code(err))
	require.Equal(t, proof.CodeCleanup, proof.Code(proof.WithCode(proof.CodeRestore, err)))
}

func TestProofFailures_JoinsConcurrentErrors(t *testing.T) {
	failures := newProofFailures(t.Context(), proof.CodeRestore)
	causes := make([]error, 32)
	var group sync.WaitGroup
	for i := range causes {
		causes[i] = fmt.Errorf("invented %d", i)
		group.Go(func() { _ = failures.record(proof.CodeRestore, causes[i]) })
	}
	group.Wait()
	require.NoError(t, failures.record(proof.CodeRestore, nil))
	require.Equal(t, proof.CodeRestore, proof.Code(failures.settle(nil)))
	_ = failures.record(proof.CodeRestore, proofdb.ErrCleanup)
	require.Equal(t, proof.CodeCleanup, proof.Code(failures.settle(nil)))
	_ = failures.record(proof.CodeRestore, proofdb.ErrBinding)
	settled := failures.settle(nil)
	require.Equal(t, proof.CodeBinding, proof.Code(settled))
	for _, cause := range causes {
		require.ErrorIs(t, settled, cause)
	}
}

func TestProofFailures_MutationIsHard(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure build.InvariantFailure
		hard    bool
	}{
		{"mutation", build.InvariantFailure{Operation: "mutation"}, true},
		{"database state", build.InvariantFailure{Operation: "search", Cause: build.FailureCause{SQLState: "57014"}}, true},
		{"comparison", build.InvariantFailure{Operation: "search", Cause: build.FailureCause{GoType: "*errors.errorString"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failures := newProofFailures(t.Context(), proof.CodeRestore)
			failures.recordMutations(build.InvariantResult{Callers: []build.InvariantCaller{{Failures: []build.InvariantFailure{tc.failure}}}})
			err := failures.settle(nil)
			if !tc.hard {
				require.NoError(t, err)
				return
			}
			require.Equal(t, proof.CodeRestore, proof.Code(err))
		})
	}
}

func TestProofTracer_RecordsDatabaseErrors(t *testing.T) {
	plain := errors.New("invented")
	for name, trace := range map[string]func(proofTracer){
		"query":   func(tr proofTracer) { tr.TraceQueryEnd(t.Context(), nil, pgx.TraceQueryEndData{Err: plain}) },
		"connect": func(tr proofTracer) { tr.TraceConnectEnd(t.Context(), pgx.TraceConnectEndData{Err: plain}) },
		"acquire": func(tr proofTracer) { tr.TraceAcquireEnd(t.Context(), nil, pgxpool.TraceAcquireEndData{Err: plain}) },
	} {
		t.Run(name, func(t *testing.T) {
			failures := newProofFailures(t.Context(), proof.CodeRestore)
			trace(proofTracer{failures: failures})
			err := failures.settle(nil)
			require.ErrorIs(t, err, plain)
			require.Equal(t, proof.CodeRestore, proof.Code(err))
		})
	}
}

type proofEmbedderFixture struct {
	build.Embedder
	err error
}

func (e proofEmbedderFixture) Recipe(context.Context) (embedding.Recipe, error) {
	return embedding.QueryRecipe1(), e.err
}

func (e proofEmbedderFixture) Embed(context.Context, string) (embedding.Vector, error) {
	return embedding.Vector{}, e.err
}

type proofDocumentFixture struct {
	build.Embedder
	err error
}

func (e proofDocumentFixture) Check(context.Context) error { return e.err }
func (e proofDocumentFixture) Build(context.Context, string, []build.Chunk, string) (build.EmbedResult, error) {
	return build.EmbedResult{}, e.err
}

func TestProofEmbedders_FailAsRuntime(t *testing.T) {
	plain := errors.New("invented")
	calls := map[string]func(error) (error, error){
		"query recipe": func(cause error) (error, error) {
			failures := newProofFailures(t.Context(), proof.CodeRestore)
			_, err := proofQueryEmbedder{source: proofEmbedderFixture{err: cause}, failures: failures}.Recipe(t.Context())
			return err, failures.settle(nil)
		},
		"query embed": func(cause error) (error, error) {
			failures := newProofFailures(t.Context(), proof.CodeRestore)
			_, err := proofQueryEmbedder{source: proofEmbedderFixture{err: cause}, failures: failures}.Embed(t.Context(), "invented")
			return err, failures.settle(nil)
		},
		"document check": func(cause error) (error, error) {
			err := proofDocumentEmbedder{proofDocumentFixture{err: cause}}.Check(t.Context())
			return err, err
		},
		"document build": func(cause error) (error, error) {
			_, err := proofDocumentEmbedder{proofDocumentFixture{err: cause}}.Build(t.Context(), "", nil, "")
			return err, err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			returned, recorded := call(plain)
			for _, err := range []error{returned, recorded} {
				require.ErrorIs(t, err, plain)
				require.Equal(t, proof.CodeRuntime, proof.Code(err))
			}
			returned, recorded = call(context.DeadlineExceeded)
			require.Equal(t, proof.CodeRuntime, proof.Code(returned))
			require.Equal(t, proof.CodeRuntime, proof.Code(recorded))
			returned, recorded = call(nil)
			require.NoError(t, returned)
			require.NoError(t, recorded)
		})
	}
}
