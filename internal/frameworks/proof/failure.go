//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"io/fs"

	"danny.vn/trachuan/internal/frameworks/build"
	"golang.org/x/sys/unix"
)

const (
	CodeUsage        = "usage"
	CodeUnsafePath   = "unsafe_path"
	CodeLocked       = "locked"
	CodeInputChanged = "input_changed"
	CodeBinding      = "binding"
	CodeRuntime      = "runtime"
	CodeIO           = "io"
	CodeCancelled    = "cancelled"
	CodeFreeze       = "freeze"
	CodeInternal     = "internal"
)

type Failure struct {
	code  string
	cause error
}

func (f *Failure) Error() string { return f.code }
func (f *Failure) Unwrap() error { return f.cause }

func fail(code string, err error) error { return &Failure{code: allowlistedCode(code), cause: err} }

func Code(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return CodeCancelled
	}
	if code := build.ProofFailureCode(err); code == CodeUnsafePath {
		return code
	}
	var failure *Failure
	if errors.As(err, &failure) {
		return allowlistedCode(failure.code)
	}
	return allowlistedCode(build.ProofFailureCode(err))
}

func allowlistedCode(code string) string {
	switch code {
	case CodeUsage, CodeUnsafePath, CodeLocked, CodeInputChanged, CodeBinding, CodeRuntime, CodeIO, CodeCancelled, CodeFreeze, CodeInternal:
		return code
	}
	return CodeInternal
}

func drift(err error) error {
	switch Code(err) {
	case CodeFreeze, CodeBinding, CodeRuntime:
		return fail(CodeInputChanged, err)
	case CodeIO:
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ENOENT) {
			return fail(CodeInputChanged, err)
		}
	}
	return err
}
