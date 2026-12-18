package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func runCorrectionImport(ctx context.Context, args []string, out, errout io.Writer, table parse.Table) int {
	if len(args) != 4 || args[2] != "--run-id" {
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks ocr correction-import <code> <version> --run-id <id>")
		return 2
	}
	cfg, err := build.ConfigFromEnv()
	if err != nil {
		failCorrectionImport(errout, "safety", err)
		return 1
	}
	prepared, err := build.PrepareConfig(cfg)
	if err != nil {
		failCorrectionImport(errout, "safety", err)
		return 1
	}
	raw, err := os.ReadFile(prepared.RegistryPath)
	if err != nil {
		failCorrectionImport(errout, "registry-read", err)
		return 1
	}
	reg, err := registry.ParseWithTable(bytes.NewReader(raw), table)
	if err != nil {
		failCorrectionImport(errout, "registry-parse", err)
		return 1
	}
	_, err = ocr.ImportCorrectionBatches(ctx, prepared.WorkDir, reg, args[0], args[1], args[3], agentOptions(prepared.SourceDir, prepared.TempDir, reg))
	if err != nil {
		failCorrectionImport(errout, ocr.CorrectionImportPhase(err), err)
		return 1
	}
	return 0
}

func failCorrectionImport(errout io.Writer, phase string, err error) {
	class := "error"
	switch {
	case errors.Is(err, context.Canceled):
		class = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		class = "deadline"
	case errors.Is(err, fs.ErrNotExist):
		class = "not-found"
	case errors.Is(err, fs.ErrPermission):
		class = "permission"
	}
	_, _ = fmt.Fprintf(errout, "correction import failed: phase=%s class=%s\n", phase, class)
}
