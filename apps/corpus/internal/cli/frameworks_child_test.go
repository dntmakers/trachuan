package cli

import (
	"context"
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/unix"

	"danny.vn/trachuan/internal/frameworks/output"
)

func TestMain(m *testing.M) {
	if path := os.Getenv("FRAMEWORKS_WORK_DIR_CHILD_PATH"); path != "" && os.Getenv(output.ChildEnvName()) != "" {
		if err := os.WriteFile(path, []byte(os.Getenv("FRAMEWORKS_WORK_DIR")), 0600); err != nil {
			os.Exit(4)
		}
		os.Exit(0)
	}
	if path := os.Getenv("FRAMEWORKS_UMASK_CHILD_PATH"); path != "" && os.Getenv(output.ChildEnvName()) != "" {
		mask := unix.Umask(0)
		unix.Umask(mask)
		if err := os.WriteFile(path, []byte(fmt.Sprintf("%04o", mask)), 0600); err != nil {
			os.Exit(4)
		}
		os.Exit(0)
	}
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
