package build

import (
	"context"
	"errors"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"golang.org/x/sys/unix"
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
	if errors.Is(err, errUnsafePath) || errors.Is(err, lawinput.ErrUnsafePath) {
		return "unsafe_path"
	}
	var failure *proofError
	if errors.As(err, &failure) {
		return failure.code
	}
	return "internal"
}

func (o RunOptions) lockFailure(err error) error {
	if o.proofSnapshot && errors.Is(err, unix.EWOULDBLOCK) {
		return proofFailure("locked", err)
	}
	return hide("release locked", err)
}

func (o RunOptions) stepFailure(step string, err error) error {
	if o.proofSnapshot {
		return proofFailure("snapshot", err)
	}
	return fmt.Errorf("%s: %w", step, err)
}

func ProofSnapshot(ctx context.Context, rel string, options RunOptions) error {
	options.proofSnapshot = true
	return RunWithOptions(ctx, rel, io.Discard, nil, nil, options)
}
