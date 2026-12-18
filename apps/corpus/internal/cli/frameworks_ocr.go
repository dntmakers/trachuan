package cli

import (
	"context"
	"fmt"
	"io"

	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
)

func popplerRendererFor(cfg build.Config, tempDir string) *ocrcheck.PopplerRenderer {
	return &ocrcheck.PopplerRenderer{
		TempDir:      tempDir,
		PDFInfoPath:  cfg.PDFInfoPath,
		PDFInfoErr:   cfg.PDFInfoErr,
		PDFToPPMPath: cfg.PDFToPPMPath,
		PDFToPPMErr:  cfg.PDFToPPMErr,
	}
}

func (deps frameworkBuildDeps) edgeConfig() (build.Config, error) {
	if deps.config.IsZero() && deps.configErr == nil {
		return build.ConfigFromEnv()
	}
	return deps.config, deps.configErr
}

func edgePoppler(load func() (build.Config, error)) (*ocrcheck.PopplerRenderer, error) {
	if load == nil {
		load = build.ConfigFromEnv
	}
	cfg, err := load()
	if err != nil {
		return nil, fmt.Errorf("OCR renderer configuration: %w", err)
	}
	return popplerRendererFor(cfg, ""), nil
}

func runFrameworksOCR(ctx context.Context, args []string, errout io.Writer, table parse.Table, cfg build.Config, cfgErr error) int {
	var err error
	switch {
	case len(args) == 3 && args[0] == "init" && args[1] == "--work-root":
		err = ocr.InitLedger(ctx, args[2])
	case len(args) == 2 && args[0] == "--abandon":
		if cfgErr != nil {
			err = cfgErr
		} else {
			err = ocr.AbandonAttempt(ctx, cfg.WorkDir, args[1])
		}
	default:
		if len(args) > 2 && args[0] != "--abandon" {
			err = runFrameworkOCRDry(ctx, args, table, cfg, cfgErr)
			break
		}
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks ocr init --work-root <dir> | ocr --abandon <attempt-id>")
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	return 0
}
