//go:build frameworksproof

package proofdb

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/builderurl"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Resources struct {
	mu         sync.Mutex
	active     sync.WaitGroup
	closed     bool
	toolFailed bool
	closers    []func() error
	cfg        stagebuild.Config
	entry      journalEntry
}

func (r *Resources) Register(close func() error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || close == nil {
		return ErrCleanup
	}
	r.closers = append(r.closers, close)
	return nil
}

type PoolSettings struct {
	MaxConns int32
	Tracer   pgx.QueryTracer
}

func (r *Resources) OpenPool(ctx context.Context) (*pgxpool.Pool, error) {
	return r.OpenPoolWith(ctx, PoolSettings{})
}

func (r *Resources) OpenPoolWith(ctx context.Context, settings PoolSettings) (*pgxpool.Pool, error) {
	r.mu.Lock()
	if r.closed || r.entry.Marker == "" {
		r.mu.Unlock()
		return nil, ErrCleanup
	}
	r.active.Add(1)
	r.mu.Unlock()
	defer r.active.Done()
	cfg, err := builderurl.PoolConfig(r.cfg.BuilderURL)
	if err != nil {
		return nil, ErrCleanup
	}
	cfg.ConnConfig.Database = r.entry.Name
	cfg.ConnConfig.Tracer = settings.Tracer
	if settings.MaxConns != 0 {
		cfg.MaxConns = settings.MaxConns
	}
	var refused atomic.Bool
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		if verifyErr := stagebuild.VerifyTemporaryConnection(ctx, conn, r.entry.Name, r.entry.Marker, r.entry.Cluster); verifyErr != nil {
			failure := resourceFailure(ctx, verifyErr)
			if errors.Is(failure, ErrCleanup) {
				refused.Store(true)
			}
			return failure
		}
		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, ErrCleanup
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		if refused.Load() {
			return nil, ErrCleanup
		}
		return nil, resourceFailure(ctx, err)
	}
	if err = r.Register(func() error { pool.Close(); return nil }); err != nil {
		pool.Close()
		return nil, ErrCleanup
	}
	return pool, nil
}

func (r *Resources) WithTool(ctx context.Context, run func(context.Context, stagebuild.Config, string) error) (result error) {
	r.mu.Lock()
	if r.closed || run == nil || r.entry.Marker == "" {
		r.mu.Unlock()
		return ErrCleanup
	}
	r.active.Add(1)
	r.mu.Unlock()
	defer r.active.Done()
	if err := stagebuild.VerifyTemporaryDatabase(ctx, r.cfg, r.entry.Name, r.entry.Marker, r.entry.Cluster); err != nil {
		return resourceFailure(ctx, err)
	}
	defer func() {
		checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := stagebuild.VerifyTemporaryDatabase(checkCtx, r.cfg, r.entry.Name, r.entry.Marker, r.entry.Cluster); err != nil {
			r.mu.Lock()
			r.toolFailed = true
			r.mu.Unlock()
			result = errors.Join(result, ErrBinding)
		}
	}()
	return run(ctx, r.cfg, r.entry.Name)
}

func (r *Resources) close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ErrCleanup
	}
	r.closed = true
	r.mu.Unlock()
	r.active.Wait()
	r.mu.Lock()
	closers := r.closers
	r.closers = nil
	r.mu.Unlock()
	var result error
	for i := len(closers) - 1; i >= 0; i-- {
		result = errors.Join(result, closeResource(closers[i]))
	}
	return result
}

func closeResource(close func() error) (result error) {
	defer func() {
		if recover() != nil {
			result = ErrCleanup
		}
	}()
	return close()
}

func resourceFailure(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
		return ctxErr
	}
	return ErrCleanup
}
