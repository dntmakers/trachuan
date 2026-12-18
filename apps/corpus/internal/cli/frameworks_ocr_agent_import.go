package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func runAgentImport(ctx context.Context, args []string, out, errout io.Writer, table parse.Table) int {
	if len(args) != 4 || args[2] != "--run-id" {
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks ocr agent-import <code> <version> --run-id <id>")
		return 2
	}
	cfg, err := build.ConfigFromEnv()
	if err != nil {
		_, _ = fmt.Fprintln(errout, "agent import failed")
		return 1
	}
	prepared, err := build.PrepareConfig(cfg)
	if err != nil {
		_, _ = fmt.Fprintln(errout, "agent import failed")
		return 1
	}
	raw, err := os.ReadFile(prepared.RegistryPath)
	if err != nil {
		_, _ = fmt.Fprintln(errout, "agent import failed")
		return 1
	}
	reg, err := registry.ParseWithTable(bytes.NewReader(raw), table)
	if err != nil {
		_, _ = fmt.Fprintln(errout, "agent import failed")
		return 1
	}
	return executeAgentImport(ctx, prepared.WorkDir, reg, args[0], args[1], args[3], agentOptions(prepared.SourceDir, prepared.TempDir, reg), out, errout, ocr.ImportAgentBatches)
}

func executeAgentImport(ctx context.Context, work string, reg *registry.Registry, code, version, run string, options ocr.AgentExportOptions, out, errout io.Writer, importer func(context.Context, string, *registry.Registry, string, string, string, ocr.AgentExportOptions) (ocr.AgentImportResult, error)) int {
	_, err := importer(ctx, work, reg, code, version, run, options)
	if err != nil {
		var batch *ocr.AgentBatchError
		if errors.As(err, &batch) {
			_, _ = fmt.Fprintf(errout, "agent import failed: batch %d invalid\n", batch.Batch)
		} else {
			_, _ = fmt.Fprintln(errout, "agent import failed")
		}
		return 1
	}
	return 0
}
