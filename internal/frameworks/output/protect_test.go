package output

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
)

func TestProtectProcessHelper(t *testing.T) {
	if os.Getenv("OUTPUT_PROTECT_HELPER") != "1" {
		return
	}
	_, _, restore, err := ProtectProcess()
	if err != nil {
		os.Exit(3)
	}
	defer restore()
	ready := os.NewFile(3, "ready")
	_, _ = io.WriteString(ready, "ready\n")
	_ = ready.Close()
	wait := os.NewFile(4, "wait")
	_, _ = io.Copy(io.Discard, wait)
	os.Exit(0)
}

func TestProtectProcess_SIGQUITDoesNotReachSharedStderr(t *testing.T) {
	readyRead, readyWrite, err := os.Pipe()
	require.NoError(t, err)
	defer func() { _ = readyRead.Close() }()
	waitRead, waitWrite, err := os.Pipe()
	require.NoError(t, err)
	defer func() { _ = waitWrite.Close() }()
	cmd := exec.Command(os.Args[0], "-test.run=^TestProtectProcessHelper$")
	cmd.Env = append(os.Environ(), "OUTPUT_PROTECT_HELPER=1")
	cmd.ExtraFiles = []*os.File{readyWrite, waitRead}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	require.NoError(t, cmd.Start())
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	_ = readyWrite.Close()
	_ = waitRead.Close()
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(readyRead).ReadString('\n')
		ready <- line
	}()
	select {
	case line := <-ready:
		require.Equal(t, "ready\n", line)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("parent did not become ready")
	}
	require.NoError(t, cmd.Process.Signal(syscall.SIGQUIT))
	done := make(chan bool, 1)
	go func() { done <- cmd.Wait() != nil }()
	select {
	case failed := <-done:
		require.True(t, failed)
	case <-testwait.Context(t, context.Background()).Done():
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("parent did not exit")
	}
	require.Empty(t, stderr.String())
}
