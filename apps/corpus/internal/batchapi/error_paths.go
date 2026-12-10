package batchapi

import (
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
)

type pathLabel struct{ path, label string }

type redactedError struct {
	err  error
	text string
}

func (e *redactedError) Error() string { return e.text }
func (e *redactedError) Unwrap() error { return e.err }

func contractCause(code, detail string, cause error) error {
	return fmt.Errorf("%w: %s: %w", &ContractError{Code: code}, detail, cause)
}

func redact(err error, labels ...pathLabel) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	var visit func(error)
	visit = func(e error) {
		switch v := e.(type) {
		case *fs.PathError:
			text = strings.ReplaceAll(text, v.Op+" "+v.Path, v.Op)
		case *os.LinkError:
			text = strings.ReplaceAll(text, v.Op+" "+v.Old+" "+v.New, v.Op)
		}
		switch u := e.(type) {
		case interface{ Unwrap() []error }:
			for _, inner := range u.Unwrap() {
				visit(inner)
			}
		case interface{ Unwrap() error }:
			if inner := u.Unwrap(); inner != nil {
				visit(inner)
			}
		}
	}
	visit(err)
	labels = slices.DeleteFunc(slices.Clone(labels), func(l pathLabel) bool { return l.path == "" })
	slices.SortFunc(labels, func(a, b pathLabel) int { return cmp.Compare(len(b.path), len(a.path)) })
	for _, l := range labels {
		text = strings.ReplaceAll(text, l.path, l.label)
	}
	if text == err.Error() {
		return err
	}
	return &redactedError{err: err, text: text}
}
