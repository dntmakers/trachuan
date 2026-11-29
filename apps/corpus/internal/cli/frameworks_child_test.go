package cli

import (
	"context"
	"os"
	"testing"

	"danny.vn/trachuan/internal/frameworks/output"
)

func TestMain(m *testing.M) {
	if os.Getenv(output.ChildEnvName()) != "" && os.Getenv("FRAMEWORKS_CHILD_CONTEXT_HELPER") == "" {
		gate, closeChild := output.OpenChild(os.Stdout, os.Stderr)
		if gate == nil {
			os.Exit(3)
		}
		ctx := WithFrameworksChild(context.Background(), gate, closeChild)
		os.Exit(Run(ctx, os.Args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}
