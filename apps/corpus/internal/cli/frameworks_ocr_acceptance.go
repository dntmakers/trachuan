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

func runAcceptance(ctx context.Context, args []string, out, errout io.Writer) int {
	if len(args) != 2 {
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks ocr acceptance <code> <version>")
		return 2
	}
	source, work, err := build.PrepareSafety()
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	raw, err := os.ReadFile("sources/frameworks.yaml")
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	reg, err := registry.Parse(bytes.NewReader(raw))
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	run, err := ocr.AcceptEdition(ctx, source, work, reg, args[0], args[1], agentOptions(source))
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	if _, err = fmt.Fprintf(out, "%s\n", run); err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	return 0
}
