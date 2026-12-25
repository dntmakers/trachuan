//go:build integration && frameworksproof

package proofdb

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type countingTracer struct{ queries atomic.Int32 }

func (c *countingTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.queries.Add(1)
	return ctx
}
func (*countingTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestAcquireHeld_DrainsStaleEntryUnderHeldLock(t *testing.T) {
	f := newDatabaseFixture(t)
	entry := f.journalEntry(t)
	f.create(t, entry, &entry.Marker)
	_, err := f.admin.Exec(t.Context(), `ALTER DATABASE `+pgx.Identifier{entry.Name}.Sanitize()+` OWNER TO `+pgx.Identifier{mustBuilderRole(t, f.cfg.BuilderURL)}.Sanitize())
	require.NoError(t, err)
	locks, err := proof.LockProof(f.work, f.proof)
	require.NoError(t, err)
	defer locks.Close()
	session, err := AcquireHeld(t.Context(), f.work, f.proof, f.cfg, locks.ProofLock())
	require.NoError(t, err)
	require.False(t, f.exists(t, entry.Name))
	require.NoFileExists(t, filepath.Join(f.work, "proof", f.proof, "cleanup", "0.json"))
	var name string
	require.NoError(t, session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, _ *Resources) error {
		return conn.QueryRow(ctx, `SELECT pg_catalog.current_database()`).Scan(&name)
	}))
	require.False(t, f.exists(t, name))
	require.NoError(t, session.Close())
	_, err = proof.LockProof(f.work, f.proof)
	require.Equal(t, proof.CodeLocked, proof.Code(err))
	locks.Close()
	again, err := proof.LockProof(f.work, f.proof)
	require.NoError(t, err)
	again.Close()
}

func TestAcquireHeld_FailedCloserKeepsJournalAndLock(t *testing.T) {
	f := newDatabaseFixture(t)
	locks, err := proof.LockProof(f.work, f.proof)
	require.NoError(t, err)
	session, err := AcquireHeld(t.Context(), f.work, f.proof, f.cfg, locks.ProofLock())
	require.NoError(t, err)
	err = session.WithDatabase(t.Context(), f.release, f.attempt, func(_ context.Context, _ *pgx.Conn, resources *Resources) error {
		return resources.Register(func() error { return context.DeadlineExceeded })
	})
	require.Equal(t, proof.CodeCleanup, proof.Code(err))
	require.ErrorIs(t, session.Close(), ErrCleanup)
	locks.Close()
	_, err = proof.LockProof(f.work, f.proof)
	require.Equal(t, proof.CodeLocked, proof.Code(err))
}

func TestResources_OpenPoolWithAppliesSettingsAndMarker(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	tracer := &countingTracer{}
	require.NoError(t, session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		pool, poolErr := resources.OpenPoolWith(ctx, PoolSettings{MaxConns: 3, Tracer: tracer})
		require.NoError(t, poolErr)
		require.EqualValues(t, 3, pool.Config().MaxConns)
		before := tracer.queries.Load()
		var got, want string
		require.NoError(t, pool.QueryRow(ctx, `SELECT pg_catalog.current_database()`).Scan(&got))
		require.NoError(t, conn.QueryRow(ctx, `SELECT pg_catalog.current_database()`).Scan(&want))
		require.Equal(t, want, got)
		require.Greater(t, tracer.queries.Load(), before)
		pool.Close()

		plain, poolErr := resources.OpenPool(ctx)
		require.NoError(t, poolErr)
		require.Nil(t, plain.Config().ConnConfig.Tracer)

		marker := resources.entry.Marker
		resources.entry.Marker = marker + "invented"
		refused, poolErr := resources.OpenPoolWith(ctx, PoolSettings{MaxConns: 1, Tracer: tracer})
		resources.entry.Marker = marker
		require.Nil(t, refused)
		require.ErrorIs(t, poolErr, ErrCleanup)
		return nil
	}))
	require.NoError(t, session.Close())
}
