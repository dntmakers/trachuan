//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

func TestCode_JoinedCausesFollowPrecedence(t *testing.T) {
	plain := errors.New("invented")
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"binding over cleanup and cancelled", errors.Join(context.Canceled, fail(CodeCleanup, plain), fail(CodeBinding, plain)), CodeBinding},
		{"cleanup over cancelled", errors.Join(context.Canceled, fail(CodeCleanup, plain)), CodeCleanup},
		{"cleanup over restore", errors.Join(fail(CodeRestore, plain), fail(CodeCleanup, plain)), CodeCleanup},
		{"cancelled over runtime", errors.Join(fail(CodeRuntime, plain), context.DeadlineExceeded), CodeCancelled},
		{"unsafe path over io", errors.Join(fail(CodeIO, plain), releaseverify.ErrUnsafePath), CodeUnsafePath},
		{"first of the rest", errors.Join(plain, fail(CodeRestore, plain), fail(CodeRuntime, plain)), CodeRestore},
		{"build after any other", errors.Join(fail(CodeBuild, plain), fail(CodeRestore, plain)), CodeRestore},
		{"nested join", fmt.Errorf("invented: %w", errors.Join(fail(CodeRestore, plain), fmt.Errorf("invented: %w", errors.Join(plain, fail(CodeBinding, plain))))), CodeBinding},
		{"no code", errors.Join(plain, plain), CodeInternal},
		{"nil", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, Code(tc.err)) })
	}
}

func TestCode_WrapperReclassifiesItsCause(t *testing.T) {
	plain := errors.New("invented")
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"input changed masks binding", fail(CodeInputChanged, fail(CodeBinding, plain)), CodeInputChanged},
		{"input changed masks joined binding", fail(CodeInputChanged, errors.Join(plain, fail(CodeBinding, plain))), CodeInputChanged},
		{"cleanup is never masked", fail(CodeInputChanged, fail(CodeCleanup, plain)), CodeCleanup},
		{"cleanup keeps over cancelled cause", fail(CodeCleanup, context.Canceled), CodeCleanup},
		{"cancelled is never masked", fail(CodeBinding, context.Canceled), CodeCancelled},
		{"unsafe path is never masked", fail(CodeFreeze, releaseverify.ErrUnsafePath), CodeUnsafePath},
		{"build yields to restore", fail(CodeBuild, fmt.Errorf("invented: %w", fail(CodeRestore, plain))), CodeRestore},
		{"build yields to binding", fail(CodeBuild, fail(CodeBinding, plain)), CodeBinding},
		{"build alone", fail(CodeBuild, plain), CodeBuild},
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
