package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/apps/corpus/internal/ocrcheck"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/pdftext"
)

func runAgentExport(ctx context.Context, args []string, out, errout io.Writer) int {
	if len(args) != 2 && (len(args) != 4 || args[2] != "--handoff") {
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks ocr agent-export <code> <version> [--handoff <id>]")
		return 2
	}
	source, work, err := build.PrepareSafety()
	if err != nil {
		_, _ = fmt.Fprintln(errout, "agent export failed")
		return 1
	}
	raw, err := os.ReadFile("sources/frameworks.yaml")
	if err != nil {
		_, _ = fmt.Fprintln(errout, "agent export failed")
		return 1
	}
	reg, err := registry.Parse(bytes.NewReader(raw))
	if err != nil {
		_, _ = fmt.Fprintln(errout, "agent export failed")
		return 1
	}
	export := ocr.ExportAgentBatches
	if len(args) == 4 {
		handoff := args[3]
		export = func(ctx context.Context, work string, reg *registry.Registry, code, version string, options ocr.AgentExportOptions) (string, int, error) {
			return ocr.ExportCorrectedCheckBatches(ctx, work, reg, code, version, handoff, options)
		}
	}
	return executeAgentExport(ctx, work, reg, args[0], args[1], agentOptions(source), out, errout, export)
}

func agentOptions(source string) ocr.AgentExportOptions {
	options := ocr.AgentExportOptions{Count: ocrcheck.CountPages, Renderer: &ocrcheck.PopplerRenderer{}}
	options.ReadPDF = func(file registry.File) ([]byte, error) {
		name, e := build.CheckedSourceFile(source, file.Path)
		if e != nil {
			return nil, e
		}
		file.Path = name
		reader := registry.Registry{Frameworks: []registry.Framework{{Files: []registry.File{file}}}}
		return reader.ReadAt(source, name)
	}
	options.Layout = func(ctx context.Context, data []byte) ([]string, error) {
		extractor, e := pdftext.NewExtractor(ctx, pdftext.NewLimiter())
		if e != nil {
			return nil, e
		}
		doc, cancel := extractor.Open(ctx, data)
		defer cancel()
		return doc.Layout()
	}
	return options
}

func executeAgentExport(ctx context.Context, work string, reg *registry.Registry, code, version string, options ocr.AgentExportOptions, out, errout io.Writer, export func(context.Context, string, *registry.Registry, string, string, ocr.AgentExportOptions) (string, int, error)) int {
	run, _, err := export(ctx, work, reg, code, version, options)
	if err != nil {
		_, _ = fmt.Fprintln(errout, "agent export failed")
		return 1
	}
	_, _ = fmt.Fprintf(out, "%s\n", run)
	return 0
}
