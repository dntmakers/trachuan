package cli

import (
	"context"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/releasefetch"
)

func runReleaseInput(ctx context.Context, args []string, _ io.Writer, stderr io.Writer) int {
	return runReleaseInputWith(ctx, args, stderr, releasefetch.Fetch)
}
func runReleaseInputWith(ctx context.Context, args []string, stderr io.Writer, fetch func(context.Context, releasefetch.Request) error) int {
	usage := func() int {
		_, _ = fmt.Fprintln(stderr, "usage: corpus release-input fetch <cc> <rel> --out <dir> [--local-dump <file>] | corpus release-input fetch frameworks <rel> --out <dir>")
		return 2
	}
	if len(args) < 3 || args[0] != "fetch" {
		return usage()
	}
	opts, err := options(args[3:], map[string]bool{"--out": true, "--local-dump": true})
	if err != nil || opts["--out"] == "" {
		return usage()
	}
	req := releasefetch.Request{Country: args[1], Release: args[2], Out: opts["--out"], LocalDump: opts["--local-dump"]}
	if err = fetch(ctx, req); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
