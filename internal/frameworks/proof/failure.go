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

const (
	CodePairedRank       = "paired_rank"
	CodePairedAbstention = "paired_abstention"
	CodeFilter           = "filter"
	CodeRetention        = "retention"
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
	return allowlistedCode(resolveCode(err).ranked)
}

type resolvedCode struct{ ranked, survivor string }

func resolveCode(err error) resolvedCode {
	var cause resolvedCode
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		for _, joined := range e.Unwrap() {
			next := resolveCode(joined)
			cause.ranked = strongerCode(cause.ranked, next.ranked)
			cause.survivor = strongerCode(cause.survivor, next.survivor)
		}
	case interface{ Unwrap() error }:
		if wrapped := e.Unwrap(); wrapped != nil {
			cause = resolveCode(wrapped)
		}
	}
	if code := ownCode(err); code != "" {
		return cause.wrappedBy(code)
	}
	return cause
}

func ownCode(err error) string {
	if coded, ok := err.(build.ProofCoded); ok {
		if code := coded.ProofCode(); allowlistedCode(code) == code {
			return code
		}
	}
	if code := build.ProofFailureCode(withoutCause{err}); code == CodeCancelled || code == CodeUnsafePath {
		return code
	}
	return ""
}

func (c resolvedCode) wrappedBy(code string) resolvedCode {
	switch code {
	case CodeCleanup, CodeCancelled, CodeUnsafePath:
		c.survivor = strongerCode(c.survivor, code)
	case CodeBuild, CodeInternal:
		if codeRank(c.ranked) < codeRank(CodeBuild) {
			return c
		}
	}
	c.ranked = code
	if c.survivor != "" {
		c.ranked = c.survivor
	}
	return c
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
	case CodeMembership, CodeControl, CodeChunk, CodeVector, CodeReplayMismatch, CodeFreeOnlyParity,
		CodePairedRank, CodePairedAbstention, CodeFilter, CodeRetention:
		return 5
	case CodeBuild:
		return 6
	case CodeInternal:
		return 7
	case "":
		return 8
	}
	return 4
}

func allowlistedCode(code string) string {
	switch code {
	case CodeUsage, CodeUnsafePath, CodeLocked, CodeInputChanged, CodeBinding, CodeRuntime, CodeRestore, CodeCleanup, CodeIO, CodeCancelled, CodeFreeze,
		CodeBuild, CodeEvidence, CodeMembership, CodeControl, CodeChunk, CodeVector, CodeReplayMismatch, CodeFreeOnlyParity, CodeInternal,
		CodePairedRank, CodePairedAbstention, CodeFilter, CodeRetention:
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
