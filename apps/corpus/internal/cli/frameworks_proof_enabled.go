//go:build frameworksproof

package cli

import (
	"context"
	"io"
	"os"

	"danny.vn/trachuan/internal/frameworks/proof"
)

func runFrameworkProof(ctx context.Context, args []string, _, _ io.Writer) int {
	child, ok := ctx.Value(frameworksChildKey{}).(frameworksChild)
	if !ok {
		return runFrameworkIsolated(ctx, args, io.Discard, io.Discard)
	}
	defer child.close()
	defer child.gate.Close()
	verb, reason := proof.Reason(args[1:])
	_ = writeFrameworkDiagnostics(os.Getenv("FRAMEWORKS_WORK_DIR"), []byte(verb+" "+reason+"\n"))
	if reason == "usage" {
		return 2
	}
	return 1
}
