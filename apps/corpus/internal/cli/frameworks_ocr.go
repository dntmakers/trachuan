package cli

import (
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/internal/frameworks/ocr"
)

func runFrameworksOCR(args []string, errout io.Writer) int {
	var err error
	switch {
	case len(args) == 3 && args[0] == "init" && args[1] == "--work-root":
		err = ocr.InitLedger(args[2])
	case len(args) == 2 && args[0] == "--abandon":
		err = ocr.AbandonAttempt(os.Getenv("FRAMEWORKS_WORK_DIR"), args[1])
	default:
		_, _ = fmt.Fprintln(errout, "usage: corpus frameworks ocr init --work-root <dir> | ocr --abandon <attempt-id>")
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintln(errout, "framework OCR state command failed")
		return 1
	}
	return 0
}
