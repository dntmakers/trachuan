package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sgreplay"
)

func runSGCache(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "replay" {
		_, _ = fmt.Fprintln(stderr, "usage: corpus sg-cache replay --before ABS --after ABS --workers N")
		return 2
	}
	flags := flag.NewFlagSet("sg-cache replay", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	before := flags.String("before", "", "")
	after := flags.String("after", "", "")
	workers := flags.Int("workers", 0, "")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "invalid replay arguments")
		return 2
	}
	if *workers < 1 || *workers > 16 {
		_, _ = fmt.Fprintln(stderr, "workers must be between 1 and 16")
		return 2
	}
	report, err := sgreplay.Replay(ctx, *before, *after, *workers)
	if err != nil {
		message := "check local input files and cache storage"
		switch {
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			message = "replay cancelled"
		case errors.Is(err, sgcache.ErrCorrupt):
			message = "cache integrity check failed"
		case errors.Is(err, sgreplay.ErrChanged):
			message = "inputs changed or became inaccessible during replay"
		case errors.Is(err, sgreplay.ErrInput):
			message = "check input directories and page files"
		}
		_, _ = fmt.Fprintln(stderr, message)
		return 1
	}
	if err := json.NewEncoder(stdout).Encode(report); err != nil {
		_, _ = fmt.Fprintln(stderr, "cannot write replay report")
		return 1
	}
	return 0
}
