package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"

	"danny.vn/trachuan/internal/frameworks/output"
	"github.com/stretchr/testify/require"
)

func TestFrameworksIsolationHelper(t *testing.T) {
	mode := os.Getenv("FRAMEWORKS_ISOLATION_TEST")
	if mode == "" {
		return
	}
	if mode != "before" {
		file := os.NewFile(3, "classification")
		_, _ = fmt.Fprintln(file, "private")
		_ = file.Close()
	}
	_, _ = fmt.Fprintln(os.Stderr, "invented private stderr")
	switch mode {
	case "before", "after":
		panic("invented private panic")
	case "signal":
		if syscall.Kill(os.Getpid(), syscall.SIGKILL) != nil {
			os.Exit(3)
		}
		for {
			runtime.Gosched()
		}
	}
	os.Exit(0)
}

type failingFrameworkWriter struct{}

func (failingFrameworkWriter) Write([]byte) (int, error) { return 0, errors.New("output rejected") }

func TestFrameworksPublicOutputHelper(t *testing.T) {
	if os.Getenv("FRAMEWORKS_PUBLIC_OUTPUT_HELPER") != "1" {
		return
	}
	file := os.NewFile(3, "classification")
	_, _ = fmt.Fprintln(file, "public")
	_ = file.Close()
	_, _ = fmt.Fprintln(os.Stdout, "invented output")
	os.Exit(0)
}

func TestFrameworksIsolation_OutputFailureReturnsError(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestFrameworksPublicOutputHelper$")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_PUBLIC_OUTPUT_HELPER=1")
	gate := output.New(failingFrameworkWriter{}, io.Discard, true)
	status := runFrameworkProcess(context.Background(), cmd, gate, []byte("0123456789abcdef"))
	gate.Close()
	require.NotZero(t, status)
}

func TestFrameworksIsolation_ChildFailuresStayPrivate(t *testing.T) {
	for _, mode := range []string{"before", "after", "signal", "fd2"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestFrameworksIsolationHelper$")
			cmd.Env = append(os.Environ(), "FRAMEWORKS_ISOLATION_TEST="+mode)
			var out, errout bytes.Buffer
			gate := output.New(&out, &errout, true)
			status := runFrameworkProcess(context.Background(), cmd, gate, []byte("0123456789abcdef"))
			gate.Close()
			require.Equal(t, "frameworks build started\n", out.String())
			require.Empty(t, errout.String())
			require.Contains(t, string(gate.Diagnostics()), "invented private stderr")
			switch mode {
			case "fd2":
				require.Zero(t, status)
			case "signal":
				require.Equal(t, 128+int(syscall.SIGKILL), status)
			default:
				require.Equal(t, 2, status)
			}
		})
	}
}
