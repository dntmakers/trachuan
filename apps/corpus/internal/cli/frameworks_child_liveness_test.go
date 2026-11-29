package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"danny.vn/trachuan/internal/frameworks/output"
	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestFrameworksChildContextHelper(t *testing.T) {
	if os.Getenv("FRAMEWORKS_CHILD_CONTEXT_HELPER") != "1" {
		return
	}
	gate, closeChild := output.OpenChild(os.Stdout, os.Stderr)
	if gate == nil {
		os.Exit(3)
	}
	ctx := WithFrameworksChild(context.Background(), gate, closeChild)
	gate.Classify(true)
	_, _ = fmt.Fprintln(os.Stdout, "ready")
	<-ctx.Done()
	if ctx.Err() != context.Canceled {
		os.Exit(4)
	}
	_, _ = fmt.Fprintln(os.Stdout, "cancelled")
	os.Exit(0)
}

func TestFrameworksChildContext_ParentDisconnectCancelsWork(t *testing.T) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	require.NoError(t, err)
	unix.CloseOnExec(fds[0])
	unix.CloseOnExec(fds[1])
	parent := os.NewFile(uintptr(fds[0]), "parent")
	child := os.NewFile(uintptr(fds[1]), "child")
	defer func() { _ = parent.Close(); _ = child.Close() }()
	token := []byte("0123456789abcdef")
	_, err = parent.Write(token)
	require.NoError(t, err)
	cmd := exec.CommandContext(testwait.Context(t, context.Background()), os.Args[0], "-test.run=^TestFrameworksChildContextHelper$")
	cmd.Env = append(os.Environ(), "FRAMEWORKS_CHILD_CONTEXT_HELPER=1", output.ChildEnvName()+"="+hex.EncodeToString(token))
	cmd.ExtraFiles = []*os.File{child}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	_ = child.Close()
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	lines := make(chan string, 2)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()
	select {
	case line := <-lines:
		require.Equal(t, "ready", line)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not start")
	}
	require.NoError(t, parent.Close())
	select {
	case line := <-lines:
		require.Equal(t, "cancelled", line)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not cancel")
	}
	require.NoError(t, cmd.Wait(), stderr.String())
}
