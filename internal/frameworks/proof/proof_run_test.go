//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type failingRunDatabase struct{ err error }

func (d failingRunDatabase) Build(context.Context, build.DatabaseRequest, func(context.Context, *pgx.Conn) error) error {
	return d.err
}

func (d failingRunDatabase) Evaluate(context.Context, build.EvaluationRequest) (build.EvaluationResult, error) {
	return build.EvaluationResult{}, d.err
}

func TestProofRun_KeepsKnownCodesUnderHeldLocks(t *testing.T) {
	plain := errors.New("invented")
	f := newFreezeFixture(t)
	f.freeze(t)
	_, locks, err := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
	require.NoError(t, err)
	defer locks.Close()
	opener := func(context.Context, *pgx.Conn) (build.CalibrationEngine, func(), error) { return nil, nil, plain }
	for i, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"plain cause", plain, CodeBuild},
		{"restore", WithCode(CodeRestore, plain), CodeRestore},
		{"locked", WithCode(CodeLocked, plain), CodeLocked},
		{"internal", WithCode(CodeInternal, plain), CodeInternal},
		{"runtime sentinel", ErrProofRuntime, CodeRuntime},
		{"joined hard errors", errors.Join(WithCode(CodeRestore, plain), WithCode(CodeCleanup, plain), WithCode(CodeBinding, plain)), CodeBinding},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := f.env.buildOptions(t.Context())
			options.TrialRetrieval4 = i%2 == 1
			rel := f.pools[i/2].Baseline
			if options.TrialRetrieval4 {
				rel = f.pools[i/2].Trial
			}
			runErr := build.ProofRun(t.Context(), rel, locks.ReleaseLock(rel), syntheticEmbedder{}, failingRunDatabase{tc.err}, options, opener)
			require.ErrorIs(t, runErr, tc.err)
			require.Equal(t, tc.want, Code(runErr))
			_, _, openErr := OpenFrozen(t.Context(), f.env, VerifyOptions{SnapshotOnly: true})
			require.Equal(t, CodeLocked, Code(openErr))
		})
	}
}
