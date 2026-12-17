//go:build frameworksproof

package build

import (
	"context"
	"errors"
	"io"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/releaseverify"
)

type proofError struct {
	code  string
	cause error
}

func (e *proofError) Error() string             { return e.code }
func (e *proofError) Unwrap() error             { return e.cause }
func proofFailure(code string, err error) error { return &proofError{code: code, cause: err} }

func ProofFailureCode(err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "cancelled"
	}
	if errors.Is(err, errUnsafePath) || errors.Is(err, lawinput.ErrUnsafePath) || errors.Is(err, releaseverify.ErrUnsafePath) {
		return "unsafe_path"
	}
	var failure *proofError
	if errors.As(err, &failure) {
		return failure.code
	}
	return "internal"
}

func ProofSnapshot(ctx context.Context, rel string, options RunOptions) error {
	options.snapshotOnly = true
	options.modeOverride = "proof-retrieval-2\n"
	options.classifyFailure = proofFailure
	return RunWithOptions(ctx, rel, io.Discard, nil, nil, options)
}
