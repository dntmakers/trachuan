package cli

import (
	"context"
	"os"
	"testing"

	"danny.vn/trachuan/internal/frameworks/output"
)

func TestMain(m *testing.M) {
	if os.Getenv(output.ChildEnvName()) != "" {
		os.Exit(Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}
