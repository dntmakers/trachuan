package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func runCorrectionExport(ctx context.Context, args []string, out, errout io.Writer, table parse.Table) int {
	if len(args) != 4 || args[2] != "--handoff" {
		_, _ = fmt.Fprintln(errout, "invalid correction export arguments")
		return 2
	}
	cfg, err := build.ConfigFromEnv()
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	prepared, err := build.PrepareConfig(cfg)
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	raw, err := os.ReadFile(prepared.RegistryPath)
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	reg, err := registry.ParseWithTable(bytes.NewReader(raw), table)
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	run, _, err := ocr.ExportCorrectionBatches(ctx, prepared.WorkDir, reg, args[0], args[1], args[3], agentOptions(prepared.SourceDir, prepared.TempDir, reg))
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	_, err = fmt.Fprintf(out, "%s\n", run)
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	return 0
}
