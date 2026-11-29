package cli

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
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

func TestFrameworksRepeatedSignalHelper(t *testing.T) {
	mode := os.Getenv("FRAMEWORKS_REPEAT_HELPER")
	if mode == "child" {
		control := os.NewFile(3, "control")
		if _, err := io.ReadFull(control, make([]byte, 16)); err != nil {
			os.Exit(4)
		}
		_, _ = fmt.Fprintln(control, "public")
		go func() { _, _ = io.Copy(io.Discard, control); os.Exit(5) }()
		signals := make(chan os.Signal, 2)
		signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
		_, _ = fmt.Fprintln(os.Stdout, "ready")
		_, _ = fmt.Fprintln(os.Stdout, (<-signals).String())
		_, _ = fmt.Fprintln(os.Stdout, (<-signals).String())
		os.Exit(0)
	}
	if mode != "parent" {
		return
	}
	ctx, stop := FrameworksSignalContext(context.Background())
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFrameworksRepeatedSignalHelper$")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_REPEAT_HELPER=child")
	gate := output.New(os.Stdout, os.Stderr, false)
	status := runFrameworkProcess(ctx, cmd, gate, []byte("0123456789abcdef"))
	stop()
	os.Exit(status)
}

func TestFrameworksIsolation_ForwardsRepeatedSignals(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) { testFrameworksRepeatedSignal(t, sig) })
	}
}

func testFrameworksRepeatedSignal(t *testing.T, second syscall.Signal) {
	t.Helper()
	cmd := exec.CommandContext(testwait.Context(t, context.Background()), os.Args[0], "-test.run=^TestFrameworksRepeatedSignalHelper$")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_REPEAT_HELPER=parent")
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Start())
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	events := make(chan string, 3)
	go func() {
		defer close(events)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			events <- scanner.Text()
		}
	}()
	waitEvent := func(want string) {
		t.Helper()
		select {
		case got := <-events:
			require.Equal(t, want, got)
		case <-testwait.Context(t, context.Background()).Done():
			t.Fatal("signal event missing")
		}
	}
	waitEvent("ready")
	require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
	waitEvent(syscall.SIGTERM.String())
	require.NoError(t, cmd.Process.Signal(second))
	waitEvent(second.String())
	require.NoError(t, cmd.Wait(), stderr.String())
}
