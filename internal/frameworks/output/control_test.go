package output

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestControlParentHelper(t *testing.T) {
	mode := os.Getenv("OUTPUT_CONTROL_HELPER")
	if mode == "child" {
		gate, closeChild := OpenChild(os.Stdout, os.Stderr)
		if gate == nil {
			_, _ = fmt.Fprintln(os.Stdout, "child-auth-failed")
			os.Exit(3)
		}
		defer closeChild()
		gate.Classify(true)
		_, _ = fmt.Fprintln(os.Stdout, "ready")
		<-gate.ParentDone()
		_, _ = fmt.Fprintln(os.Stdout, "cancelled")
		os.Exit(0)
	}
	if mode != "parent" {
		return
	}
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		os.Exit(4)
	}
	unix.CloseOnExec(fds[0])
	unix.CloseOnExec(fds[1])
	parent := os.NewFile(uintptr(fds[0]), "parent")
	child := os.NewFile(uintptr(fds[1]), "child")
	token := []byte("0123456789abcdef")
	if _, err = parent.Write(token); err != nil {
		os.Exit(5)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestControlParentHelper$")
	cmd.Env = append(os.Environ(), "OUTPUT_CONTROL_HELPER=child", ChildEnvName()+"="+hex.EncodeToString(token))
	cmd.ExtraFiles = []*os.File{child}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if cmd.Start() != nil {
		os.Exit(6)
	}
	_ = child.Close()
	_ = cmd.Wait()
	_ = parent.Close()
	os.Exit(0)
}

func TestControl_ParentDeathCancelsChild(t *testing.T) {
	cmd := exec.CommandContext(testwait.Context(t, context.Background()), os.Args[0], "-test.run=^TestControlParentHelper$")
	cmd.Env = append(os.Environ(), "OUTPUT_CONTROL_HELPER=parent")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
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
		t.Fatal("child did not become ready")
	}
	require.NoError(t, cmd.Process.Signal(syscall.SIGKILL))
	select {
	case line := <-lines:
		require.Equal(t, "cancelled", line)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not observe parent death")
	}
	select {
	case _, ok := <-lines:
		require.False(t, ok)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not exit")
	}
	require.Error(t, cmd.Wait())
}
