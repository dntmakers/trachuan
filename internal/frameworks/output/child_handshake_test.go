package output

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/testwait"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestForgedChildHelper(t *testing.T) {
	if os.Getenv("OUTPUT_FORGED_HELPER") != "1" {
		return
	}
	gate, closeChild := OpenChild(os.Stdout, os.Stderr)
	if gate != nil {
		defer closeChild()
		_, _ = gate.Stdout().Write([]byte("invented private output"))
		os.Exit(2)
	}
	os.Exit(0)
}

func TestOpenChild_RejectsNonPipeOutput(t *testing.T) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	require.NoError(t, err)
	child := os.NewFile(uintptr(fds[0]), "child")
	parent := os.NewFile(uintptr(fds[1]), "parent")
	defer func() { _ = child.Close(); _ = parent.Close() }()
	_, err = parent.Write(bytes.Repeat([]byte{0xaa}, 16))
	require.NoError(t, err)
	out, err := os.CreateTemp(t.TempDir(), "output")
	require.NoError(t, err)
	defer func() { _ = out.Close() }()
	cmd := exec.CommandContext(testwait.Context(t, context.Background()), os.Args[0], "-test.run=^TestForgedChildHelper$")
	cmd.Env = append(os.Environ(), "OUTPUT_FORGED_HELPER=1", ChildEnvName()+"="+strings.Repeat("a", 32))
	cmd.ExtraFiles = []*os.File{child}
	cmd.Stdout = out
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Run())
	require.Empty(t, stderr.String())
	info, err := out.Stat()
	require.NoError(t, err)
	require.Zero(t, info.Size())
}

func TestOpenChild_RejectsSocketWithoutNonce(t *testing.T) {
	for _, nonce := range [][]byte{nil, bytes.Repeat([]byte{0xbb}, 16)} {
		fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		require.NoError(t, err)
		readEnd := os.NewFile(uintptr(fds[0]), "child")
		writeEnd := os.NewFile(uintptr(fds[1]), "parent")
		defer func() { _ = readEnd.Close(); _ = writeEnd.Close() }()
		if nonce != nil {
			_, err = writeEnd.Write(nonce)
			require.NoError(t, err)
		}
		cmd := exec.CommandContext(testwait.Context(t, context.Background()), os.Args[0], "-test.run=^TestForgedChildHelper$")
		cmd.Env = append(os.Environ(), "OUTPUT_FORGED_HELPER=1", ChildEnvName()+"="+strings.Repeat("a", 32))
		cmd.ExtraFiles = []*os.File{readEnd}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		runErr := cmd.Run()
		_ = readEnd.Close()
		_ = writeEnd.Close()
		require.NoError(t, runErr)
		require.Empty(t, stdout.String())
		require.Empty(t, stderr.String())
	}
}

func TestOpenChild_RejectsForgedMarkerWithoutHandshake(t *testing.T) {
	readEnd, writeEnd, err := os.Pipe()
	require.NoError(t, err)
	defer func() { _ = readEnd.Close(); _ = writeEnd.Close() }()
	cmd := exec.CommandContext(testwait.Context(t, context.Background()), os.Args[0], "-test.run=^TestForgedChildHelper$")
	cmd.Env = append(os.Environ(), "OUTPUT_FORGED_HELPER=1", ChildEnvName()+"="+strings.Repeat("a", 32))
	cmd.ExtraFiles = []*os.File{readEnd}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	require.NoError(t, cmd.Run())
	require.Empty(t, stdout.String())
	require.Empty(t, stderr.String())
}
