//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

func codeRanks() [][]string {
	return [][]string{
		{CodeBinding},
		{CodeCleanup},
		{CodeCancelled},
		{CodeUnsafePath},
		{CodeUsage, CodeLocked, CodeInputChanged, CodeRuntime, CodeRestore, CodeIO, CodeFreeze, CodeEvidence},
		{CodeMembership, CodeControl, CodeChunk, CodeVector, CodeReplayMismatch, CodeFreeOnlyParity, CodePairedRank, CodePairedAbstention, CodeFilter, CodeRetention},
		{CodeBuild},
		{CodeInternal},
		{""},
	}
}

func rankOf(code string) int {
	return slices.IndexFunc(codeRanks(), func(rank []string) bool { return slices.Contains(rank, code) })
}

func survives(code string) bool {
	return code == CodeCleanup || code == CodeCancelled || code == CodeUnsafePath
}

func joinedCode(codes ...string) string {
	best := ""
	for _, code := range codes {
		if rankOf(code) < rankOf(best) {
			best = code
		}
	}
	return best
}

func wrappedCode(outer string, causes ...string) string {
	kept := []string{}
	for _, code := range append([]string{outer}, causes...) {
		if survives(code) {
			kept = append(kept, code)
		}
	}
	cause := joinedCode(causes...)
	switch {
	case (outer == CodeBuild || outer == CodeInternal) && rankOf(cause) < rankOf(CodeBuild):
		return cause
	case len(kept) > 0:
		return joinedCode(kept...)
	}
	return outer
}

func codedCause(code string) error {
	switch code {
	case "":
		return errors.New("invented")
	case CodeCancelled:
		return context.Canceled
	case CodeUnsafePath:
		return releaseverify.ErrUnsafePath
	case CodeMembership, CodeControl, CodeChunk, CodeVector:
		return PoolCode(code)
	}
	return fail(code, errors.New("invented"))
}

func TestCode_EveryOrderedPairFollowsTheRule(t *testing.T) {
	all := slices.Concat(codeRanks()...)
	require.Len(t, all, 25)
	for _, first := range all {
		for _, second := range all {
			joined := errors.Join(codedCause(first), codedCause(second))
			require.Equal(t, allowlistedCode(joinedCode(first, second)), Code(joined), "join %q %q", first, second)
			if first == "" {
				require.Equal(t, allowlistedCode(second), Code(fmt.Errorf("invented: %w", codedCause(second))), "wrap %q", second)
				continue
			}
			require.Equal(t, wrappedCode(first, second), Code(fail(first, fmt.Errorf("invented: %w", codedCause(second)))), "%q over %q", first, second)
		}
	}
}

func TestCode_JoinInsideWrapperInsideJoin(t *testing.T) {
	classes := []string{CodeBinding, CodeCleanup, CodeCancelled, CodeUnsafePath, CodeRestore, CodeInputChanged, CodeVector, CodeBuild, CodeInternal, ""}
	for _, outer := range classes[:9] {
		for _, first := range classes {
			for _, second := range classes {
				wrapped := fail(outer, fmt.Errorf("invented: %w", errors.Join(codedCause(first), codedCause(second))))
				inner := wrappedCode(outer, first, second)
				require.Equal(t, inner, Code(wrapped), "%q over %q %q", outer, first, second)
				for _, beside := range classes {
					joined := errors.Join(codedCause(beside), wrapped)
					require.Equal(t, joinedCode(beside, inner), Code(joined), "%q beside %q over %q %q", beside, outer, first, second)
				}
			}
		}
	}
}

func TestCode_SurvivorOutlivesAStrongerJoin(t *testing.T) {
	plain := errors.New("invented")
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"binding hides cleanup in a join", errors.Join(fail(CodeBinding, plain), fail(CodeCleanup, plain)), CodeBinding},
		{"a wrapper brings cleanup back", fail(CodeInputChanged, errors.Join(fail(CodeBinding, plain), fail(CodeCleanup, plain))), CodeCleanup},
		{"through build", fail(CodeInputChanged, fail(CodeBuild, errors.Join(fail(CodeBinding, plain), context.Canceled))), CodeCancelled},
		{"through an outer join", fail(CodeFreeze, errors.Join(plain, fail(CodeBuild, errors.Join(fail(CodeBinding, plain), releaseverify.ErrUnsafePath)))), CodeUnsafePath},
		{"drift of binding and cleanup", drift(errors.Join(fail(CodeBinding, plain), fail(CodeCleanup, plain))), CodeCleanup},
		{"drift of binding and cancelled", drift(errors.Join(fail(CodeBinding, plain), context.Canceled)), CodeCancelled},
		{"drift of binding", drift(fail(CodeBinding, plain)), CodeInputChanged},
		{"internal beside runtime", errors.Join(fail(CodeInternal, plain), ErrProofRuntime), CodeRuntime},
		{"pool code beside restore", errors.Join(PoolVector, fail(CodeRestore, plain)), CodeRestore},
		{"evidence beside pool code", errors.Join(PoolVector, ErrVectorEvidence), CodeEvidence},
		{"no code", errors.Join(plain, plain), CodeInternal},
		{"nil", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, Code(tc.err)) })
	}
}

func TestCode_SentinelsKeepTheirCode(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{ErrProofRuntime, CodeRuntime},
		{proofRuntimeError{cause: errors.New("invented")}, CodeRuntime},
		{proofRuntimeError{cause: context.Canceled}, CodeCancelled},
		{ErrVectorEvidence, CodeEvidence},
		{PoolMembership, CodeMembership},
		{PoolControl, CodeControl},
		{PoolChunk, CodeChunk},
		{PoolVector, CodeVector},
	} {
		require.Equal(t, tc.want, Code(fmt.Errorf("invented: %w", tc.err)), tc.want)
	}
	require.Equal(t, "runtime", ErrProofRuntime.Error())
	require.Equal(t, "vector", ErrVectorEvidence.Error())
}

func TestWithCode_AllowsOnlyKnownCodes(t *testing.T) {
	cause := errors.New("invented")
	for _, code := range []string{
		CodeUsage, CodeUnsafePath, CodeLocked, CodeInputChanged, CodeBinding, CodeRuntime, CodeRestore, CodeCleanup, CodeIO, CodeCancelled, CodeFreeze,
		CodeBuild, CodeEvidence, CodeMembership, CodeControl, CodeChunk, CodeVector, CodeReplayMismatch, CodeFreeOnlyParity, CodeInternal,
		CodePairedRank, CodePairedAbstention, CodeFilter, CodeRetention,
	} {
		err := WithCode(code, cause)
		require.Equal(t, code, Code(err), code)
		require.Equal(t, code, err.Error(), code)
		require.ErrorIs(t, err, cause, code)
	}
	require.Equal(t, CodeInternal, Code(WithCode("invented", cause)))
	require.Equal(t, CodeInternal, WithCode("invented", cause).Error())
	require.NoError(t, WithCode(CodeCleanup, nil))
}

func TestStepFailure_IgnoresContextLeaves(t *testing.T) {
	plain := errors.New("invented")
	for _, tc := range []struct {
		name     string
		err      error
		want     string
		survivor string
		dropped  bool
	}{
		{"deadline alone", context.DeadlineExceeded, CodeRestore, "", true},
		{"cancellation alone", context.Canceled, CodeRestore, "", true},
		{"coded cancellation", fail(CodeCancelled, plain), CodeRestore, "", true},
		{"deadline under runtime", proofRuntimeError{cause: context.DeadlineExceeded}, CodeRuntime, "", true},
		{"deadline under build", fail(CodeBuild, context.DeadlineExceeded), CodeRestore, "", true},
		{"deadline beside unsafe path", errors.Join(context.DeadlineExceeded, releaseverify.ErrUnsafePath), CodeUnsafePath, CodeUnsafePath, true},
		{"deadline beside runtime", errors.Join(ErrProofRuntime, context.DeadlineExceeded), CodeRuntime, "", true},
		{"deadline beside cleanup", errors.Join(context.DeadlineExceeded, fail(CodeCleanup, plain)), CodeCleanup, CodeCleanup, true},
		{"deadline beside binding and cleanup", errors.Join(context.DeadlineExceeded, fail(CodeBinding, plain), fail(CodeCleanup, plain)), CodeBinding, CodeCleanup, true},
		{"deadline beside binding and unsafe path", errors.Join(context.DeadlineExceeded, fail(CodeBinding, plain), releaseverify.ErrUnsafePath), CodeBinding, CodeUnsafePath, true},
		{"coded cancellation hidden by binding", errors.Join(fail(CodeBinding, plain), fail(CodeCancelled, plain)), CodeBinding, "", true},
		{"deadline under a wrapped join", fail(CodeIO, errors.Join(context.DeadlineExceeded, releaseverify.ErrUnsafePath)), CodeUnsafePath, CodeUnsafePath, true},
		{"uncoded", plain, CodeRestore, "", false},
		{"uncoded beside build", errors.Join(fail(CodeBuild, plain), plain), CodeRestore, "", false},
		{"uncoded beside internal", errors.Join(plain, fail(CodeInternal, plain)), CodeRestore, "", false},
		{"unknown code", unknownCode{}, CodeRestore, "", false},
		{"evidence", fail(CodeEvidence, plain), CodeEvidence, "", false},
		{"gate code", errors.Join(PoolVector, plain), CodeVector, "", false},
		{"binding and cleanup", errors.Join(fail(CodeBinding, plain), fail(CodeCleanup, plain)), CodeBinding, CodeCleanup, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := StepFailure(CodeRestore, tc.err)
			require.Equal(t, tc.want, Code(got))
			outer := CodeInputChanged
			if tc.survivor != "" {
				outer = tc.survivor
			}
			require.Equal(t, outer, Code(fail(CodeInputChanged, got)))
			if tc.dropped {
				require.NotErrorIs(t, got, context.DeadlineExceeded)
				require.NotErrorIs(t, got, context.Canceled)
				return
			}
			require.ErrorIs(t, got, tc.err)
		})
	}
	require.NoError(t, StepFailure(CodeRestore, nil))
}

type unknownCode struct{}

func (unknownCode) Error() string     { return "invented" }
func (unknownCode) ProofCode() string { return "invented" }
