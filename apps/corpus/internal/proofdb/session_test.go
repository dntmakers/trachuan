//go:build frameworksproof

package proofdb

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"github.com/stretchr/testify/require"
)

func TestLocalDatabase_RejectsRemoteFallback(t *testing.T) {
	for _, raw := range []string{
		"postgres://invented@example.invalid/postgres",
		"postgres://invented@localhost/postgres?host=127.0.0.1,example.invalid",
		"not-a-database-url",
	} {
		require.False(t, localDatabase(raw))
	}
	for _, raw := range []string{
		"postgres://invented@localhost/postgres",
		"postgres://invented@127.0.0.1/postgres",
		"postgres://invented@[::1]/postgres",
	} {
		require.True(t, localDatabase(raw))
	}
}

func TestAcquire_RejectsRemoteDatabase(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	id := "0123456789abcdef0123456789abcdef"
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", id), 0700))
	session, err := Acquire(context.Background(), work, id, stagebuild.Config{BuilderURL: "postgres://invented@example.invalid/postgres"})
	if session != nil {
		_ = session.Close()
	}
	require.Error(t, err)
}

func TestAcquire_RejectsCanceledContext(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	id := "0123456789abcdef0123456789abcdef"
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", id), 0700))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	session, err := Acquire(ctx, work, id, stagebuild.Config{BuilderURL: "postgres://invented@127.0.0.1/postgres"})
	if session != nil {
		_ = session.Close()
	}
	require.ErrorIs(t, err, context.Canceled)
}

func TestAcquire_ExcludesConcurrentOwner(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	id := "0123456789abcdef0123456789abcdef"
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", id), 0700))
	session, err := Acquire(context.Background(), work, id, stagebuild.Config{BuilderURL: "postgres://invented@127.0.0.1/postgres"})
	require.NoError(t, err)
	_, err = Acquire(context.Background(), work, id, stagebuild.Config{BuilderURL: "postgres://invented@127.0.0.1/postgres"})
	require.True(t, errors.Is(err, ErrLocked))
	require.NoError(t, session.Close())
	session, err = Acquire(context.Background(), work, id, stagebuild.Config{BuilderURL: "postgres://invented@127.0.0.1/postgres"})
	require.NoError(t, err)
	require.NoError(t, session.Close())
}
