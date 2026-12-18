//go:build frameworksproof

package cli

import (
	"context"
	"io"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
)

func runFrameworkProof(ctx context.Context, args []string, cfg build.Config, cfgErr error) int {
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
			status, reason = runProofSnapshot(ctx, args[2:], cfg, cfgErr, build.ProofSnapshot)
		case "freeze":
			status, reason = runProofFreeze(ctx, args[2:], cfg, cfgErr, defaultProofFreeze)
		}
	}
	if status != 0 {
		_ = writeFrameworkDiagnostics(cfg.WorkDir, []byte(verb+" "+reason+"\n"))
	}
	return status
}

func runProofSnapshot(ctx context.Context, args []string, cfg build.Config, cfgErr error, run func(context.Context, string, build.RunOptions) error) (status int, reason string) {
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
	if cfgErr != nil {
		return 1, build.ProofFailureCode(cfgErr)
	}
	work := resolvedWorkRoot(cfg.WorkDir)
	options := newFrameworkBuildOptionsWithConfig(build.NewLazyPDFRuntime(ctx), parse.Default(), cfg, resolvedTempDir(work, cfg.TempDir))
	options.Config = cfg
	options.TrialRetrieval4 = trial
	options.LawReleases = selections
	if err = run(ctx, rel, options); err != nil {
		return 1, build.ProofFailureCode(err)
	}
	return 0, ""
}

func runProofFreeze(ctx context.Context, args []string, cfg build.Config, cfgErr error, run func(context.Context, build.Config, string, []proof.Pool) error) (status int, reason string) {
	defer func() {
		if recover() != nil {
			status, reason = 1, proof.CodeInternal
		}
	}()
	id, pools, err := proof.ParseFreezeArgs(args)
	if err != nil {
		return 2, proof.CodeUsage
	}
	if cfgErr != nil {
		return 1, proof.CodeInternal
	}
	if err = run(ctx, cfg, id, pools); err != nil {
		code := proof.Code(err)
		if code == proof.CodeUsage {
			return 2, code
		}
		return 1, code
	}
	return 0, ""
}

func defaultProofFreeze(ctx context.Context, cfg build.Config, id string, pools []proof.Pool) error {
	env, err := proof.DefaultEnv(ctx, cfg, id)
	if err != nil {
		return err
	}
	env.OCRCapture = ocr.CaptureService{Renderer: popplerRendererFor(cfg, resolvedTempDir(resolvedWorkRoot(cfg.WorkDir), cfg.TempDir))}
	_, err = proof.Freeze(ctx, env, pools)
	return err
}
