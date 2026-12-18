//go:build frameworksproof

package cli

import (
	"context"
	"io"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/lawinput"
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
	} else if verb == "snapshot" {
		status, reason = runProofSnapshot(ctx, args[2:], cfg, cfgErr, build.ProofSnapshot)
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
