package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"danny.vn/trachuan/internal/frameworks/build"

	"danny.vn/trachuan/internal/frameworks/command"
	"danny.vn/trachuan/internal/frameworks/output"
)

func runWithSignals(run func(context.Context) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx)
}

func run(args []string, out, errout io.Writer) int {
	gate := output.New(out, errout, false)
	restoreLogger := gate.InstallLogger()
	defer restoreLogger()
	defer gate.Close()
	gate.Classify(false)
	err := runWithSignals(func(ctx context.Context) error {
		return command.RunWithExtractor(ctx, args, gate.Stdout(), build.NewLazyPDFRuntime(ctx))
	})
	if err != nil {
		_, _ = fmt.Fprintln(gate.Stderr(), err)
		return 1
	}
	return 0
}

func main() {
	out, errout := output.ProcessStreams()
	os.Exit(run(os.Args[1:], out, errout))
}
