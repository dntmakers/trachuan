package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/ocr"
)

func runFrameworksOCR(ctx context.Context, args []string, errout io.Writer, table parse.Table) int {
	var err error
	switch {
	case len(args) == 3 && args[0] == "init" && args[1] == "--work-root":
		err = ocr.InitLedger(ctx, args[2])
	case len(args) == 2 && args[0] == "--abandon":
		err = ocr.AbandonAttempt(ctx, os.Getenv("FRAMEWORKS_WORK_DIR"), args[1])
	default:
		if len(args) > 2 && args[0] != "--abandon" {
			err = runFrameworkOCRDry(ctx, args, table)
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
