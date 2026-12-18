//go:build frameworksproof

package cli

import (
	"context"
	"io"
	"os"

	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
)

func runFrameworkProof(ctx context.Context, args []string, _, _ io.Writer) int {
	child, ok := ctx.Value(frameworksChildKey{}).(frameworksChild)
	if !ok {
		return runFrameworkIsolated(ctx, args, io.Discard, io.Discard)
	}
	defer child.close()
	defer child.gate.Close()
	verb, reason := proof.Reason(args[1:])
	status := 1
	if reason == "usage" {
		status = 2
	} else {
		switch verb {
		case "snapshot":
			status, reason = runProofSnapshot(ctx, args[2:], build.ProofSnapshot)
		case "freeze":
			status, reason = runProofFreeze(ctx, args[2:], defaultProofFreeze)
		}
	}
	if status != 0 {
		_ = writeFrameworkDiagnostics(os.Getenv("FRAMEWORKS_WORK_DIR"), []byte(verb+" "+reason+"\n"))
	}
	return status
}

func runProofSnapshot(ctx context.Context, args []string, run func(context.Context, string, build.RunOptions) error) (status int, reason string) {
	defer func() {
		if recover() != nil {
			status, reason = 1, "internal"
		}
	}()
	rel, raw, trial, err := parseFrameworkBuildFlags(args)
	if err != nil {
		return 2, "usage"
	}
	selections, err := lawinput.ParseSelections(raw)
	if err != nil {
		return 2, "usage"
	}
	options := newFrameworkBuildOptions(build.NewLazyPDFRuntime(ctx), parse.Default())
	options.TrialRetrieval4 = trial
	options.LawReleases = selections
	if err = run(ctx, rel, options); err != nil {
		return 1, build.ProofFailureCode(err)
	}
	return 0, ""
}

func runProofFreeze(ctx context.Context, args []string, run func(context.Context, string, []proof.Pool) error) (status int, reason string) {
	defer func() {
		if recover() != nil {
			status, reason = 1, proof.CodeInternal
		}
	}()
	id, pools, err := proof.ParseFreezeArgs(args)
	if err != nil {
		return 2, proof.CodeUsage
	}
	if err = run(ctx, id, pools); err != nil {
		code := proof.Code(err)
		if code == proof.CodeUsage {
			return 2, code
		}
		return 1, code
	}
	return 0, ""
}

func defaultProofFreeze(ctx context.Context, id string, pools []proof.Pool) error {
	env, err := proof.DefaultEnv(ctx, os.Getenv("FRAMEWORKS_WORK_DIR"), id)
	if err != nil {
		return err
	}
	env.OCRCapture = ocr.CaptureService{Renderer: &ocrcheck.PopplerRenderer{}}
	_, err = proof.Freeze(ctx, env, pools)
	return err
}
