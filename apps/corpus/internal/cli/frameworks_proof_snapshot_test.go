//go:build frameworksproof

package cli

import (
	"context"
	"errors"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
)

func TestProofSnapshot_Dispatch(t *testing.T) {
	called := false
	code, reason := runProofSnapshot(t.Context(), []string{"20990101", "--trial-retrieval-4"}, build.Config{}, nil, func(_ context.Context, rel string, opts build.RunOptions) error {
		called = true
		if rel != "20990101" || !opts.TrialRetrieval4 {
			t.Fatal("incorrect options")
		}
		return nil
	})
	if !called || code != 0 || reason != "" {
		t.Fatal("snapshot not dispatched")
	}
	code, reason = runProofSnapshot(t.Context(), []string{"20990101"}, build.Config{}, nil, func(context.Context, string, build.RunOptions) error { return errors.New("private value") })
	if code != 1 || reason != "internal" {
		t.Fatal("unknown error not mapped")
	}
	code, reason = runProofSnapshot(t.Context(), []string{"20990101"}, build.Config{}, nil, func(context.Context, string, build.RunOptions) error { panic("private value") })
	if code != 1 || reason != "internal" {
		t.Fatal("panic not mapped")
	}
}

func TestProofSnapshot_ConfigErrorStopsBeforeRunning(t *testing.T) {
	called := false
	code, reason := runProofSnapshot(t.Context(), []string{"20990101"}, build.Config{}, errors.New("private value"), func(context.Context, string, build.RunOptions) error {
		called = true
		return nil
	})
	if called || code != 1 || reason != "internal" {
		t.Fatalf("configuration error not refused: called=%t code=%d reason=%q", called, code, reason)
	}
}
