package cli

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"

	"danny.vn/trachuan/internal/frameworks/output"
	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
)

type readyOutput struct{ ready chan struct{} }

func (w readyOutput) Write(p []byte) (int, error) {
	select {
	case w.ready <- struct{}{}:
	default:
	}
	return len(p), nil
}

func TestFrameworksSoftHelper(t *testing.T) {
	if os.Getenv("FRAMEWORKS_SOFT_HELPER") != "1" {
		return
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT)
	file := os.NewFile(3, "classification")
	_, _ = io.WriteString(file, "public\n")
	_ = file.Close()
	_, _ = io.WriteString(os.Stdout, "ready\n")
	sig := <-ch
	if os.WriteFile(os.Getenv("FRAMEWORKS_SOFT_RESULT"), []byte(sig.String()), 0600) != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

type signalReason struct{ signal os.Signal }

func (r signalReason) Error() string     { return "signal" }
func (r signalReason) Signal() os.Signal { return r.signal }

func TestFrameworksIsolation_CancelLetsChildFinish(t *testing.T) {
	for _, sig := range []os.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			testFrameworksSoftSignal(t, sig)
		})
	}
}

func testFrameworksSoftSignal(t *testing.T, sig os.Signal) {
	t.Helper()
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(context.Canceled)
	marker := t.TempDir() + "/result"
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFrameworksSoftHelper$")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_SOFT_HELPER=1", "FRAMEWORKS_SOFT_RESULT="+marker)
	ready := make(chan struct{}, 1)
	gate := output.New(readyOutput{ready: ready}, io.Discard, true)
	done := make(chan int, 1)
	go func() { done <- runFrameworkProcess(ctx, cmd, gate, []byte("0123456789abcdef")) }()
	select {
	case <-ready:
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not become ready")
	}
	cancel(signalReason{signal: sig})
	select {
	case status := <-done:
		require.Zero(t, status)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not exit")
	}
	data, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, sig.String(), string(data))
}
