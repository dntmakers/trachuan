//go:build frameworksproof

package proof

import (
	"errors"
	"io/fs"

	"danny.vn/trachuan/internal/frameworks/build"
	"golang.org/x/sys/unix"
)

const (
	CodeUsage          = "usage"
	CodeUnsafePath     = "unsafe_path"
	CodeLocked         = "locked"
	CodeInputChanged   = "input_changed"
	CodeBinding        = "binding"
	CodeRuntime        = "runtime"
	CodeRestore        = "restore"
	CodeCleanup        = "cleanup"
	CodeIO             = "io"
	CodeCancelled      = "cancelled"
	CodeFreeze         = "freeze"
	CodeBuild          = "build"
	CodeEvidence       = "evidence"
	CodeMembership     = "membership"
	CodeControl        = "control"
	CodeChunk          = "chunk"
	CodeVector         = "vector"
	CodeReplayMismatch = "replay_mismatch"
	CodeFreeOnlyParity = "free_only_parity"
	CodeInternal       = "internal"
)

type Failure struct {
	code  string
	cause error
}

func (f *Failure) Error() string     { return f.code }
func (f *Failure) Unwrap() error     { return f.cause }
func (f *Failure) ProofCode() string { return f.code }

type codedSentinel struct{ message, code string }

func (e codedSentinel) Error() string     { return e.message }
func (e codedSentinel) ProofCode() string { return e.code }

func fail(code string, err error) error { return &Failure{code: allowlistedCode(code), cause: err} }

func WithCode(code string, err error) error {
	if err == nil {
		return nil
	}
	return fail(code, err)
}

func Code(err error) string {
	if err == nil {
		return ""
	}
	return allowlistedCode(resolveCode(err))
}

func resolveCode(err error) string {
	inner := ""
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		for _, cause := range e.Unwrap() {
			inner = strongerCode(inner, resolveCode(cause))
		}
	case interface{ Unwrap() error }:
		if cause := e.Unwrap(); cause != nil {
			inner = resolveCode(cause)
		}
	}
	if coded, ok := err.(build.ProofCoded); ok {
		if code := coded.ProofCode(); allowlistedCode(code) == code {
			return reclassifiedCode(code, inner)
		}
	}
	switch code := build.ProofFailureCode(withoutCause{err}); code {
	case CodeCancelled, CodeUnsafePath:
		return strongerCode(code, inner)
	}
	return inner
}

type withoutCause struct{ err error }

func (e withoutCause) Error() string { return e.err.Error() }
func (e withoutCause) Is(target error) bool {
	if e.err == target {
		return true
	}
	matcher, ok := e.err.(interface{ Is(error) bool })
	return ok && matcher.Is(target)
}

func strongerCode(first, second string) string {
	if codeRank(second) < codeRank(first) {
		return second
	}
	return first
}

func codeRank(code string) int {
	switch code {
	case CodeBinding:
		return 0
	case CodeCleanup:
		return 1
	case CodeCancelled:
		return 2
	case CodeUnsafePath:
		return 3
	case CodeBuild:
		return 5
	case "":
		return 6
	}
	return 4
}

func reclassifiedCode(code, cause string) string {
	switch {
	case code == CodeCleanup:
		return code
	case cause == CodeCleanup, cause == CodeCancelled, cause == CodeUnsafePath:
		return cause
	case code == CodeBuild && cause != "":
		return cause
	}
	return code
}

func allowlistedCode(code string) string {
	switch code {
	case CodeUsage, CodeUnsafePath, CodeLocked, CodeInputChanged, CodeBinding, CodeRuntime, CodeRestore, CodeCleanup, CodeIO, CodeCancelled, CodeFreeze,
		CodeBuild, CodeEvidence, CodeMembership, CodeControl, CodeChunk, CodeVector, CodeReplayMismatch, CodeFreeOnlyParity, CodeInternal:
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
