package main

import (
	"context"
	"io"
	"os"

	"danny.vn/trachuan/apps/corpus/internal/cli"
	"danny.vn/trachuan/internal/frameworks/output"
)

func main() {
	out, errout := output.ProcessStreams()
	private := len(os.Args) > 2 && os.Args[1] == "frameworks" && (os.Args[2] == "build" || os.Args[2] == "ocr" || cli.IsFrameworksProof(os.Args[2:]))
	var restore func()
	if private {
		originalOut := out
		var err error
		out, errout, restore, err = output.ProtectProcess()
		if err != nil {
			if os.Args[2] == "build" && !cli.IsFrameworksProof(os.Args[2:]) {
				_, _ = io.WriteString(originalOut, "frameworks build started\n")
			}
			os.Exit(1)
		}
	}
	child, closeChild := output.OpenChild(out, errout)
	if child != nil && restore != nil {
		restore()
	}
	ctx, stop := cli.FrameworksSignalContext(context.Background())
	if child != nil {
		ctx = cli.WithFrameworksChild(ctx, child, closeChild)
	}
	code := cli.Run(ctx, os.Args[1:], out, errout)
	stop()
	os.Exit(code)
}
