//go:build frameworksproof

package proofdb

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func loopbackBuilder(t *testing.T, accepted func()) stagebuild.Config {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			accepted()
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() { _ = listener.Close(); <-done })
	return stagebuild.Config{BuilderURL: canonicalBuilder(t, "postgres://invented:secret@"+listener.Addr().String()+"/postgres")}
}

func TestSession_EarlyRefusalReportsItsCause(t *testing.T) {
	use := func(context.Context, *pgx.Conn, *Resources) error { t.Error("callback ran"); return nil }
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *Session, string, context.CancelFunc)
		attempt string
		use     func(context.Context, *pgx.Conn, *Resources) error
		want    string
	}{
		{"cancelled before", func(_ *testing.T, _ *Session, _ string, cancel context.CancelFunc) { cancel() }, otherID, use, proof.CodeCancelled},
		{"cancelled while reading the cluster", func(t *testing.T, s *Session, _ string, cancel context.CancelFunc) {
			s.cfg = loopbackBuilder(t, cancel)
		}, otherID, use, proof.CodeCancelled},
		{"unreachable cluster", func(t *testing.T, s *Session, _ string, _ context.CancelFunc) {
			s.cfg = loopbackBuilder(t, func() {})
		}, otherID, use, proof.CodeRuntime},
		{"closed session", func(t *testing.T, s *Session, _ string, _ context.CancelFunc) { require.NoError(t, s.Close()) }, otherID, use, proof.CodeInternal},
		{"identity", func(*testing.T, *Session, string, context.CancelFunc) {}, "invented", use, proof.CodeBinding},
		{"no callback", func(*testing.T, *Session, string, context.CancelFunc) {}, otherID, nil, proof.CodeBinding},
		{"missing journal sequence", func(t *testing.T, _ *Session, cleanup string, _ context.CancelFunc) {
			require.NoError(t, os.Remove(filepath.Join(cleanup, "next")))
		}, otherID, use, proof.CodeIO},
		{"unsafe journal sequence", func(t *testing.T, _ *Session, cleanup string, _ context.CancelFunc) {
			require.NoError(t, os.Chmod(filepath.Join(cleanup, "next"), 0644))
		}, otherID, use, proof.CodeUnsafePath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, cfg := heldWork(t)
			session, err := Acquire(t.Context(), work, heldID, cfg)
			require.NoError(t, err)
			t.Cleanup(func() { _ = session.Close() })
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cleanup := filepath.Join(work, "proof", heldID, "cleanup")
			tc.prepare(t, session, cleanup, cancel)
			err = session.WithDatabase(ctx, "20990101", tc.attempt, tc.use)
			require.Equal(t, tc.want, proof.Code(err))
			require.NotErrorIs(t, err, ErrCleanup)
			names, err := filepath.Glob(filepath.Join(cleanup, "*.json"))
			require.NoError(t, err)
			require.Empty(t, names)
		})
	}
}

func TestClusterFailure_CodesInvalidIdentity(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, clusterFailure(t.Context(), "1", nil))
	require.Equal(t, proof.CodeBinding, proof.Code(clusterFailure(t.Context(), "0", nil)))
	require.Equal(t, proof.CodeRuntime, proof.Code(clusterFailure(t.Context(), "", errors.New("invented"))))
	require.Equal(t, proof.CodeRuntime, proof.Code(clusterFailure(t.Context(), "", context.DeadlineExceeded)))
	require.Equal(t, proof.CodeCancelled, proof.Code(clusterFailure(cancelled, "", errors.New("invented"))))
	require.Equal(t, proof.CodeBinding, proof.Code(clusterFailure(cancelled, "0", nil)))
}

func TestResourceFailure_NeedsTheContextAsCause(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	require.Equal(t, context.Canceled, resourceFailure(cancelled, fmt.Errorf("invented: %w", context.Canceled)))
	require.Equal(t, ErrCleanup, resourceFailure(cancelled, errors.New("invented")))
	require.Equal(t, ErrCleanup, resourceFailure(t.Context(), context.DeadlineExceeded))
}

func TestSession_CancelledCallTakesNoSlot(t *testing.T) {
	work, cfg := heldWork(t)
	session, err := Acquire(t.Context(), work, heldID, cfg)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err = session.WithDatabase(ctx, "20990101", otherID, func(context.Context, *pgx.Conn, *Resources) error { t.Error("callback ran"); return nil })
	require.Equal(t, proof.CodeCancelled, proof.Code(err))
	next, err := os.ReadFile(filepath.Join(work, "proof", heldID, "cleanup", "next"))
	require.NoError(t, err)
	require.Equal(t, "0\n", string(next))
	require.NoError(t, session.Close())
}

func TestAcquire_CancelledDrainStaysCleanup(t *testing.T) {
	work, _ := heldWork(t)
	j, err := openJournal(work, heldID)
	require.NoError(t, err)
	entry, err := newEntry(work, heldID, "20990101", otherID, 0)
	require.NoError(t, err)
	entry.Cluster = "1"
	require.NoError(t, j.writeAtomic("next", []byte("1\n"), true))
	require.NoError(t, j.record(entry))
	require.NoError(t, j.close())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	session, err := Acquire(ctx, work, heldID, loopbackBuilder(t, cancel))
	require.Nil(t, session)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.Equal(t, proof.CodeCleanup, proof.Code(err))
	require.FileExists(t, filepath.Join(work, "proof", heldID, "cleanup", "0.json"))
}

func TestSession_FailedRecordIsCleanupOnlyWithAnEntry(t *testing.T) {
	work, cfg := heldWork(t)
	session, err := Acquire(t.Context(), work, heldID, cfg)
	require.NoError(t, err)
	defer func() { _ = session.Close() }()
	plain := errors.New("invented")
	require.Equal(t, proof.CodeIO, proof.Code(session.journal.recordFailure(0, plain)))
	path := filepath.Join(work, "proof", heldID, "cleanup", "0.json")
	require.NoError(t, os.WriteFile(path, []byte("{}\n"), 0600))
	require.ErrorIs(t, session.journal.recordFailure(0, plain), ErrCleanup)
	require.NoError(t, os.Remove(path))
	require.NoError(t, session.journal.dir.Close())
	require.ErrorIs(t, session.journal.recordFailure(0, plain), ErrCleanup)
	session.journal.dir = nil
}
