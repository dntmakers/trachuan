//go:build frameworksproof

package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/output"
	"danny.vn/trachuan/internal/frameworks/proof"
)

func TestProofFreeze_Dispatch(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	called := false
	args := []string{id, "--pool", "base=20990101,20990102", "--pool", "two=20990103,20990104"}
	code, reason := runProofFreeze(t.Context(), args, build.Config{}, nil, func(_ context.Context, _ build.Config, gotID string, pools []proof.Pool) error {
		called = true
		if gotID != id || len(pools) != 2 || pools[0].Name != "base" || pools[0].Baseline != "20990101" || pools[0].Trial != "20990102" {
			t.Fatal("incorrect freeze arguments")
		}
		return nil
	})
	if !called || code != 0 || reason != "" {
		t.Fatalf("freeze not dispatched: called=%t code=%d reason=%q", called, code, reason)
	}
	code, reason = runProofFreeze(t.Context(), args, build.Config{}, nil, func(context.Context, build.Config, string, []proof.Pool) error {
		return errors.New("private secret text")
	})
	if code != 1 || reason != "internal" {
		t.Fatalf("unknown error not mapped: code=%d reason=%q", code, reason)
	}
	code, reason = runProofFreeze(t.Context(), args, build.Config{}, nil, func(context.Context, build.Config, string, []proof.Pool) error {
		panic("private secret text")
	})
	if code != 1 || reason != "internal" {
		t.Fatalf("panic not mapped: code=%d reason=%q", code, reason)
	}
	root := proofTestRoot(t)
	t.Setenv("FRAMEWORKS_WORK_DIR", root)
	var out, errout bytes.Buffer
	gate := output.New(&out, &errout, false)
	ctx := WithFrameworksChild(context.Background(), gate, func() {})
	status := runFrameworksWithDeps(ctx, []string{"proof", "freeze", id, "--pool", "base=20990101,20990102"}, &out, &errout, frameworkBuildDeps{})
	if status != 1 || out.Len() != 0 || errout.Len() != 0 {
		t.Fatalf("status=%d stdout=%q stderr=%q", status, out.String(), errout.String())
	}
	proofAssertDiagnostics(t, root, "freeze io\n")
}

func TestProofFreeze_ConfigErrorStopsBeforeRunning(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	called := false
	code, reason := runProofFreeze(t.Context(), []string{id, "--pool", "base=20990101,20990102"}, build.Config{}, errors.New("private value"), func(context.Context, build.Config, string, []proof.Pool) error {
		called = true
		return nil
	})
	if called || code != 1 || reason != "internal" {
		t.Fatalf("configuration error not refused: called=%t code=%d reason=%q", called, code, reason)
	}
}
