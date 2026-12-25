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
	"danny.vn/trachuan/internal/builderurl"
	"github.com/stretchr/testify/require"
)

func canonicalBuilder(t *testing.T, raw string) string {
	t.Helper()
	canonical, err := builderurl.Canonical(raw)
	require.NoError(t, err)
	return canonical
}

func TestLocalDatabase_AcceptsOnlySingleVerifiedEndpoint(t *testing.T) {
	for _, raw := range []string{
		"postgres://invented:secret@127.0.0.1:25433/postgres?hostaddr=127.0.0.1",
		"postgres://invented:secret@127.0.0.1:25433/postgres?target_session_attrs=any",
		"postgres://invented:secret@127.0.0.1:25433/postgres?target_session_attrs=read-write",
		"postgres://invented:secret@10.0.0.1:25433/postgres",
		"postgres://invented:secret@example.invalid:25433/postgres",
	} {
		require.False(t, localDatabase(canonicalBuilder(t, raw)), raw)
	}
	for _, raw := range []string{
		"postgres://invented@example.invalid:25433/postgres",
		"postgres://invented@localhost:25433/postgres",
		"postgres://invented@127.0.0.1/postgres",
		"postgres://invented@/postgres?host=%2Fprivate%2Ftmp",
		"postgres://invented@127.0.0.1:25433,127.0.0.1:25433/postgres",
		"postgres://invented@127.0.0.1,127.0.0.1:25433/postgres",
		"postgres://invented@127.0.0.1%2C127.0.0.1:25433/postgres",
		"postgres://invented@[::1,127.0.0.1]:25433/postgres",
		"postgres://invented@/postgres?host=127.0.0.1,127.0.0.1&port=25433",
		"postgres://invented@/postgres?host=127.0.0.1&port=25433,25433",
		"postgres://invented@127.0.0.1:25433/postgres?host=127.0.0.1",
		"postgres://invented@127.0.0.1:25433/postgres?port=25433",
		"postgres://invented@/postgres?host=127.0.0.1&host=127.0.0.1&port=25433",
		"postgres://invented@127.0.0.1:25433/postgres?hostaddr=127.0.0.1",
		"postgres://invented@127.0.0.1:25433/postgres?target_session_attrs=any",
		"postgres://invented@127.0.0.1:25433/postgres?target_session_attrs=read-write",
		"postgres://invented@127.0.0.1:25433/postgres?service=invented",
		"postgres://invented@127.0.0.1:25433/postgres?servicefile=%2Finvented",
		"postgres://invented@127.0.0.1:25433/postgres#?target_session_attrs=any",
		"postgres://invented@127.0.0.1:25433/postgres?target_session_attrs =any",
		"postgres://invented@127.0.0.1:025433/postgres",
		"postgres://invented@10.0.0.1:25433/postgres",
		"postgres://invented@[fe80::1%25lo0]:25433/postgres",
		"postgres://invented@/postgres?host=private%2Ftmp&port=25433",
		"postgres://invented@/postgres?host=%2Fprivate%2F..%2Ftmp&port=25433",
		"host=127.0.0.1 port=25433 user=invented",
		"not-a-database-url",
	} {
		require.False(t, localDatabase(raw), raw)
	}
	for _, raw := range []string{
		"postgres://invented:secret@127.0.0.1:25433/postgres",
		"postgresql://invented:secret@127.0.0.1:25433/postgres?sslmode=disable",
		"postgres://invented:secret@127.0.0.1:25433/postgres?sslmode=require",
		"postgres://invented:secret@127.0.0.1:25433/postgres?search_path=public",
		"postgres://invented:secret@[::1]:25433/postgres",
		"postgres://invented:secret@/postgres?host=%2Fprivate%2Ftmp&port=25433",
		"postgres://invented:secret@:25433/postgres?host=%2Fprivate%2Ftmp",
	} {
		require.True(t, localDatabase(canonicalBuilder(t, raw)), raw)
	}
	canonical := canonicalBuilder(t, "postgres://invented:secret@127.0.0.1:25433/postgres")
	t.Setenv("PGTARGETSESSIONATTRS", "read-write")
	require.False(t, localDatabase(canonical))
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
	session, err := Acquire(context.Background(), work, id, stagebuild.Config{BuilderURL: canonicalBuilder(t, "postgres://invented:secret@example.invalid:5432/postgres")})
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
	session, err := Acquire(ctx, work, id, stagebuild.Config{BuilderURL: canonicalBuilder(t, "postgres://invented:secret@127.0.0.1:25433/postgres")})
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
	session, err := Acquire(context.Background(), work, id, stagebuild.Config{BuilderURL: canonicalBuilder(t, "postgres://invented:secret@127.0.0.1:25433/postgres")})
	require.NoError(t, err)
	_, err = Acquire(context.Background(), work, id, stagebuild.Config{BuilderURL: canonicalBuilder(t, "postgres://invented:secret@127.0.0.1:25433/postgres")})
	require.True(t, errors.Is(err, ErrLocked))
	require.NoError(t, session.Close())
	session, err = Acquire(context.Background(), work, id, stagebuild.Config{BuilderURL: canonicalBuilder(t, "postgres://invented:secret@127.0.0.1:25433/postgres")})
	require.NoError(t, err)
	require.NoError(t, session.Close())
}

func TestSession_CloserFailureKeepsProofLock(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	id := "0123456789abcdef0123456789abcdef"
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", id), 0700))
	j, err := openJournal(work, id)
	require.NoError(t, err)
	session := &Session{journal: j, closerFailed: true}
	require.ErrorIs(t, session.Close(), ErrCleanup)
	runtime.GC()
	runtime.GC()
	cfg := stagebuild.Config{BuilderURL: canonicalBuilder(t, "postgres://invented:secret@127.0.0.1:25433/postgres")}
	require.ErrorIs(t, Drain(context.Background(), work, id, cfg), ErrLocked)
	_, err = Acquire(context.Background(), work, id, cfg)
	require.ErrorIs(t, err, ErrLocked)
}
