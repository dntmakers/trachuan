//go:build integration && frameworksproof

package proofdb

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestResources_RefuseWrongClusterBeforeUse(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	var name string
	called := false
	err = session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		require.NoError(t, conn.QueryRow(ctx, `SELECT pg_catalog.current_database()`).Scan(&name))
		resources.entry.Cluster = "1"
		pool, poolErr := resources.OpenPool(ctx)
		require.Nil(t, pool)
		require.ErrorIs(t, poolErr, ErrCleanup)
		return resources.WithTool(ctx, func(context.Context, stagebuild.Config, string) error {
			called = true
			return nil
		})
	})
	require.ErrorIs(t, err, ErrCleanup)
	require.False(t, called)
	require.NotEmpty(t, name)
	require.False(t, f.exists(t, name))
	require.NoError(t, session.Close())
}

func TestResources_CanceledToolStillDrops(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	var name string
	called := false
	err = session.WithDatabase(ctx, f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		require.NoError(t, conn.QueryRow(ctx, `SELECT pg_catalog.current_database()`).Scan(&name))
		cancel()
		return resources.WithTool(ctx, func(context.Context, stagebuild.Config, string) error {
			called = true
			return nil
		})
	})
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, called)
	require.NotEmpty(t, name)
	require.False(t, f.exists(t, name))
	require.NoError(t, session.Close())
}

type cancelTracer struct{ cancel context.CancelFunc }

func (cancelTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}
func (c cancelTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) { c.cancel() }

type expiredContext struct{ context.Context }

func (expiredContext) Err() error { return context.DeadlineExceeded }

func TestResources_OpenPoolWithSeparatesContextFromCleanup(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	require.NoError(t, session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, _ *pgx.Conn, resources *Resources) error {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		for _, done := range []context.Context{cancelled, expiredContext{cancelled}} {
			pool, poolErr := resources.OpenPool(done)
			require.Nil(t, pool)
			require.Equal(t, done.Err(), poolErr)
		}
		cluster := resources.entry.Cluster
		defer func() { resources.entry.Cluster = cluster }()
		resources.entry.Cluster = "1"
		during, interrupt := context.WithCancel(ctx)
		defer interrupt()
		pool, poolErr := resources.OpenPoolWith(during, PoolSettings{MaxConns: 1, Tracer: cancelTracer{interrupt}})
		require.Nil(t, pool)
		require.ErrorIs(t, during.Err(), context.Canceled)
		require.Equal(t, ErrCleanup, poolErr)
		return nil
	}))
	require.NoError(t, session.Close())
}

type entryContext struct {
	context.Context
	cancel  context.CancelFunc
	pattern string
	after   int32
	calls   *atomic.Int32
}

func (c entryContext) Err() error {
	if names, _ := filepath.Glob(c.pattern); len(names) != 0 && c.calls.Add(1) > c.after {
		c.cancel()
	}
	return c.Context.Err()
}

func TestSession_CancelledAfterRecordStaysCleanup(t *testing.T) {
	for _, tc := range []struct {
		name     string
		after    int32
		template string
	}{{"before create", 0, ""}, {"during a failed create", 1, "frameworks_invented_missing"}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDatabaseFixture(t)
			session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
			require.NoError(t, err)
			if tc.template != "" {
				session.cfg.Template = tc.template
			}
			inner, cancel := context.WithCancel(t.Context())
			defer cancel()
			pattern := filepath.Join(f.work, "proof", f.proof, "cleanup", "*.json")
			ctx := entryContext{Context: inner, cancel: cancel, pattern: pattern, after: tc.after, calls: &atomic.Int32{}}
			err = session.WithDatabase(ctx, f.release, f.attempt, func(context.Context, *pgx.Conn, *Resources) error {
				t.Error("callback ran")
				return nil
			})
			require.ErrorIs(t, err, context.Canceled)
			require.ErrorIs(t, err, ErrCleanup)
			require.Equal(t, proof.CodeCleanup, proof.Code(err))
			names, err := filepath.Glob(pattern)
			require.NoError(t, err)
			require.Len(t, names, 1)
			require.ErrorIs(t, session.Close(), ErrCleanup)
			require.NoError(t, Drain(t.Context(), f.work, f.proof, f.cfg))
			names, err = filepath.Glob(pattern)
			require.NoError(t, err)
			require.Empty(t, names)
		})
	}
}
