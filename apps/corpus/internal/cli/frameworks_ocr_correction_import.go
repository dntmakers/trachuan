package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func runCorrectionImport(ctx context.Context, args []string, out, errout io.Writer) int {
	if len(args) != 4 || args[2] != "--run-id" {
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks ocr correction-import <code> <version> --run-id <id>")
		return 2
	}
	source, work, err := build.PrepareSafety()
	if err != nil {
		_, _ = fmt.Fprintln(errout, "correction import failed")
		return 1
	}
	raw, err := os.ReadFile("sources/frameworks.yaml")
	if err != nil {
		_, _ = fmt.Fprintln(errout, "correction import failed")
		return 1
	}
	reg, err := registry.Parse(bytes.NewReader(raw))
	if err != nil {
		_, _ = fmt.Fprintln(errout, "correction import failed")
		return 1
	}
	_, err = ocr.ImportCorrectionBatches(ctx, work, reg, args[0], args[1], args[3], agentOptions(source))
	if err != nil {
		_, _ = fmt.Fprintln(errout, "correction import failed")
		return 1
	}
	return 0
}
