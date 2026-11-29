package ocr

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/output"
	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestLedgerParentDeathHelper(t *testing.T) {
	mode := os.Getenv("OCR_PARENT_DEATH_HELPER")
	if mode == "child" {
		gate, closeChild := output.OpenChild(os.Stdout, os.Stderr)
		if gate == nil {
			os.Exit(3)
		}
		defer closeChild()
		gate.Classify(true)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() { <-gate.ParentDone(); cancel() }()
		announced := false
		flockLedger = func(fd, flags int) error {
			err := unix.Flock(fd, flags)
			if !announced && (errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN)) {
				announced = true
				_, _ = fmt.Fprintln(os.Stdout, "locking")
			}
			return err
		}
		l, err := openLedgerWithContext(ctx, os.Getenv("OCR_TEST_MANAGED"), os.Getenv("OCR_TEST_WORK"), time.Now)
		if err == nil {
			err = l.abandonContext(ctx, os.Getenv("OCR_TEST_ATTEMPT"), time.Now())
			_ = l.Close()
		}
		if !errors.Is(err, context.Canceled) {
			os.Exit(4)
		}
		_, _ = fmt.Fprintln(os.Stdout, "cancelled")
		os.Exit(0)
	}
	if mode != "parent" {
		return
	}
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		os.Exit(5)
	}
	unix.CloseOnExec(fds[0])
	unix.CloseOnExec(fds[1])
	parent := os.NewFile(uintptr(fds[0]), "parent")
	child := os.NewFile(uintptr(fds[1]), "child")
	token := []byte("0123456789abcdef")
	if _, err = parent.Write(token); err != nil {
		os.Exit(6)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLedgerParentDeathHelper$")
	cmd.Env = append(os.Environ(), "OCR_PARENT_DEATH_HELPER=child", output.ChildEnvName()+"="+hex.EncodeToString(token))
	cmd.ExtraFiles = []*os.File{child}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if cmd.Start() != nil {
		os.Exit(7)
	}
	_ = child.Close()
	_ = cmd.Wait()
	_ = parent.Close()
	os.Exit(0)
}

func TestLedgerCancel_ParentKilledWhileWaiting(t *testing.T) {
	l, id, _ := cancellationFixture(t)
	managed, work := l.lock.path, l.work
	before, err := os.ReadFile(filepath.Join(work, "ocr", "ledger.jsonl"))
	require.NoError(t, err)
	cmd := exec.CommandContext(testwait.Context(t, context.Background()), os.Args[0], "-test.run=^TestLedgerParentDeathHelper$")
	cmd.Env = append(os.Environ(), "OCR_PARENT_DEATH_HELPER=parent", "OCR_TEST_MANAGED="+managed, "OCR_TEST_WORK="+work, "OCR_TEST_ATTEMPT="+id)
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
		_ = l.Close()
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
		require.Equal(t, "locking", line)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not wait on lock")
	}
	require.NoError(t, cmd.Process.Signal(syscall.SIGKILL))
	select {
	case line := <-lines:
		require.Equal(t, "cancelled", line)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not cancel")
	}
	select {
	case _, ok := <-lines:
		require.False(t, ok)
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("child did not exit")
	}
	require.Error(t, cmd.Wait())
	after, err := os.ReadFile(filepath.Join(work, "ocr", "ledger.jsonl"))
	require.NoError(t, err)
	require.Equal(t, before, after)
}
