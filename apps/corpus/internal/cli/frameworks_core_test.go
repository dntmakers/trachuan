package cli

import (
	"context"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestFrameworksCoreLimitHelper(t *testing.T) {
	if os.Getenv("FRAMEWORKS_CORE_HELPER") != "1" {
		return
	}
	var limit unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_CORE, &limit) != nil {
		os.Exit(2)
	}
	if limit.Max == 0 {
		os.Exit(0)
	}
	limit.Cur = 1024
	if limit.Max < limit.Cur {
		limit.Cur = limit.Max
	}
	if unix.Setrlimit(unix.RLIMIT_CORE, &limit) != nil {
		os.Exit(3)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = runFrameworkIsolated(ctx, []string{"build", "20990101"}, os.Stdout, os.Stderr)
	if unix.Getrlimit(unix.RLIMIT_CORE, &limit) != nil || limit.Cur != 0 {
		os.Exit(4)
	}
	os.Exit(0)
}

func TestFrameworksIsolation_DisablesCoreDumpsInParent(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestFrameworksCoreLimitHelper$")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_CORE_HELPER=1")
	data, err := cmd.CombinedOutput()
	require.NoError(t, err, string(data))
}
