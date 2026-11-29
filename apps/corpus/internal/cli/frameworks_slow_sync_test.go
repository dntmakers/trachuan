package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"danny.vn/trachuan/internal/frameworks/output"
	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
)

type phaseOutput struct{ events chan string }

func (w phaseOutput) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimSpace(string(p)), "\n") {
		if line != "" {
			w.events <- line
		}
	}
	return len(p), nil
}

func TestFrameworksSlowSyncHelper(t *testing.T) {
	if os.Getenv("FRAMEWORKS_SLOW_SYNC_HELPER") != "1" {
		return
	}
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	file := os.NewFile(3, "classification")
	_, _ = fmt.Fprintln(file, "public")
	_ = file.Close()
	_, _ = fmt.Fprintln(os.Stdout, "sync-started")
	<-signals
	_, _ = fmt.Fprintln(os.Stdout, "soft-cancel")
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		os.Exit(2)
	}
	if err := os.WriteFile(os.Getenv("FRAMEWORKS_SYNC_RESULT"), []byte("complete"), 0600); err != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

func TestFrameworksIsolation_SoftCancelDoesNotKillStartedSync(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	marker := filepath.Join(t.TempDir(), "result")
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFrameworksSlowSyncHelper$")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_SLOW_SYNC_HELPER=1", "FRAMEWORKS_SYNC_RESULT="+marker)
	read, write := io.Pipe()
	cmd.Stdin = read
	defer func() { _ = write.Close(); _ = read.Close() }()
	events := make(chan string, 4)
	gate := output.New(phaseOutput{events: events}, io.Discard, true)
	done := make(chan int, 1)
	go func() { done <- runFrameworkProcess(ctx, cmd, gate, []byte("0123456789abcdef")) }()
	completed := false
	defer func() {
		cancel()
		_ = write.Close()
		if !completed {
			<-done
		}
	}()
	select {
	case event := <-events:
		require.Equal(t, "sync-started", event)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("sync did not start")
	}
	cancel()
	select {
	case event := <-events:
		require.Equal(t, "soft-cancel", event)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not receive soft cancellation")
	}
	require.Zero(t, cmd.WaitDelay)
	_, err := io.WriteString(write, "finish\n")
	require.NoError(t, err)
	require.NoError(t, write.Close())
	select {
	case status := <-done:
		completed = true
		require.Zero(t, status)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("sync did not finish")
	}
	data, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, "complete", string(data))
}
