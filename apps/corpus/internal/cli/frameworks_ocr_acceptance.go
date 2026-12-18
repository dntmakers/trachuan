package cli

import (
	"context"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
)

func runAcceptance(ctx context.Context, args []string, out, errout io.Writer, table parse.Table) int {
	if len(args) != 2 {
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks ocr acceptance <code> <version>")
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
	reg, err := build.SourceRegistryAt(prepared.RegistryPath, table)
	if err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	run, err := ocr.AcceptEdition(ctx, prepared.SourceDir, prepared.WorkDir, reg, args[0], args[1], agentOptions(prepared.SourceDir, prepared.TempDir, reg))
	return reportAcceptance(out, errout, run, err)
}

func reportAcceptance(out, errout io.Writer, run string, err error) int {
	if err != nil {
		if run != "" {
			_, _ = fmt.Fprintf(errout, "acceptance %s was published before the failure\n", run)
		}
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	if _, err = fmt.Fprintf(out, "%s\n", run); err != nil {
		_, _ = fmt.Fprintln(errout, err)
		return 1
	}
	return 0
}
