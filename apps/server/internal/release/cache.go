package release

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/puddle/v2"
)

type cacheEntry struct {
	opening       bool
	revalidating  bool
	openErr       error
	openingDone   chan struct{}
	retired       bool
	leases        int
	country       string
	name          string
	stopCounters  chan struct{}
	countersDone  chan struct{}
	engine        *retrieval.Engine
	frameworks    *serve.Engine
	identity      ServingIdentity
	validationErr error
	generation    uint64
	validatePool  func(context.Context) error
	pool          *pgxpool.Pool
	closePool     func()
	closeOnce     sync.Once
}

func (entry *cacheEntry) close(engine *retrieval.Engine) {
	entry.closeOnce.Do(func() {
		if entry.stopCounters != nil {
			close(entry.stopCounters)
			<-entry.countersDone
		}
		if engine != nil {
			engine.Close()
			entry.logCounters(engine)
		}
		if entry.closePool != nil {
			entry.closePool()
		}
	})
}

func (r *Resolver) load(ctx context.Context, country, name string) (*cacheEntry, error) {
	r.mu.Lock()
	if r.closed || r.active[country] != name {
		r.mu.Unlock()
		return nil, ErrExpired
	}
	if r.entries == nil {
		r.entries = make(map[string]*cacheEntry)
	}
	entry := r.entries[name]
	if entry == nil {
		entry = &cacheEntry{country: country, name: strings.TrimPrefix(name, r.prefix(country)), generation: r.generation}
		r.entries[name] = entry
	}
	if r.Frameworks != nil && entry.openErr != nil {
		err := entry.openErr
		r.mu.Unlock()
		return nil, err
	}
	generation := r.generation
	engine := entry.engine
	hadEngine := engine != nil || entry.frameworks != nil
	entry.opening = true
	entry.revalidating = hadEngine
	entry.openingDone = make(chan struct{})
	r.mu.Unlock()
	status := "failed"
	if !hadEngine && r.Frameworks != nil && r.Logger != nil {
		defer func() { r.Logger.Info("frameworks release", "release", entry.name, "status", status) }()
	}
	var err error
	validationSucceeded := !hadEngine
	if hadEngine {
		if entry.validatePool != nil {
			err = entry.validatePool(ctx)
			validationSucceeded = err == nil
		} else if entry.pool != nil {
			err = entry.pool.Ping(ctx)
			validationSucceeded = err == nil
		}
	} else {
		engine, err = r.open(ctx, name, entry)
	}
	if err == nil {
		err = ctx.Err()
		validationSucceeded = validationSucceeded && err == nil
	}
	if err == nil && engine == nil && entry.frameworks == nil {
		err = errors.New("opener returned no engine")
	}
	r.mu.Lock()
	entry.opening = false
	entry.revalidating = false
	close(entry.openingDone)
	entry.openingDone = nil
	if engine != nil {
		entry.engine = engine
	}
	if r.closed || entry.retired || r.entries[name] != entry || r.active[country] != name || r.generation != generation || entry.generation != generation {
		entry.retired = true
		if entry.engine != nil {
			entry.engine.Retire()
		}
		if entry.leases == 0 {
			r.cleanupLocked(entry)
		}
		r.mu.Unlock()
		return nil, ErrExpired
	}
	if err != nil {
		if hadEngine {
			entry.validationErr = err
		}
		if r.Frameworks != nil {
			entry.openErr = err
			entry.retired = true
			if entry.leases == 0 {
				r.cleanupLocked(entry)
			}
			r.mu.Unlock()
			return nil, fmt.Errorf("open frameworks engine: %w", err)
		}
		empty := !hadEngine || databaseGone(err)
		if empty {
			delete(r.entries, name)
			entry.retired = true
			if entry.engine != nil {
				entry.engine.Retire()
			}
		}
		if empty && entry.leases == 0 {
			r.cleanupLocked(entry)
		}
		r.mu.Unlock()
		if databaseGone(err) {
			return nil, ErrExpired
		}
		return nil, fmt.Errorf("open corpus engine: %w", err)
	}
	if validationSucceeded {
		entry.validationErr = nil
	}
	entry.engine = engine
	if engine != nil {
		entry.startCounters(engine)
		engine.StartSparsePostings(func(outcome retrieval.PostingsOutcome) {
			if r.OnPostings != nil {
				r.OnPostings(engine.Release().Rel, outcome)
			}
		})
	}
	status = "opened"
	r.mu.Unlock()
	return entry, nil
}

func (r *Resolver) open(ctx context.Context, name string, entry *cacheEntry) (*retrieval.Engine, error) {
	if r.Frameworks != nil {
		return nil, r.openFrameworks(ctx, name, entry)
	}
	if r.Open != nil {
		engine, closePool, err := r.Open(ctx, name)
		r.mu.Lock()
		entry.closePool = closePool
		r.mu.Unlock()
		return engine, err
	}
	if r.EmbedderFor == nil {
		return nil, errors.New("missing release embedder factory")
	}
	if entry.pool == nil {
		cfg, err := poolConfig(r.URLTemplate, name)
		if err != nil {
			return nil, err
		}
		wait := r.readerWait(entry.name)
		cfg.ConnConfig.Tracer = wait
		pool, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			return nil, fmt.Errorf("create corpus pool: %w", err)
		}
		r.mu.Lock()
		if r.closed || r.entries[name] != entry {
			r.mu.Unlock()
			pool.Close()
			return nil, ErrExpired
		}
		stopWait := make(chan struct{})
		waitDone := make(chan struct{})
		go func() { defer close(waitDone); wait.run(stopWait) }()
		entry.pool = pool
		entry.closePool = func() { pool.Close(); close(stopWait); <-waitDone }
		r.mu.Unlock()
	}
	options := r.Options
	if options.Now == nil {
		options.Now = r.Clock
	}
	if options.Profile == "" {
		options.Profile = "serving"
	}
	if err := entry.pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("connect corpus: %w", err)
	}
	metadata, err := retrieval.ReadRelease(ctx, entry.pool)
	if err != nil {
		return nil, err
	}
	if !recipeAllowed(metadata.DenseRecipe.QueryHash, r.AllowTestRecipe) {
		if r.OnTestRecipeRefused != nil {
			r.OnTestRecipeRefused()
		}
		return nil, errors.New("test recipe refused")
	}
	embedder := r.EmbedderFor(metadata.DenseRecipe.QueryHash, metadata.DenseRecipe.Query)
	engine, err := retrieval.Open(ctx, entry.pool, embedder, options)
	if err != nil {
		return nil, err
	}
	metadata = engine.Release()
	if metadata.Country != entry.country || "corpus_"+metadata.Country+"_"+metadata.Rel != name {
		return engine, errors.New("corpus release identity differs from database name")
	}
	var oid uint32
	if err := entry.pool.QueryRow(ctx, "SELECT oid FROM pg_database WHERE datname = current_database()").Scan(&oid); err != nil {
		return engine, fmt.Errorf("read corpus database identity: %w", err)
	}
	r.mu.Lock()
	entry.identity = ServingIdentity{Database: name, OID: oid, Release: metadata.Rel, QueryHash: metadata.DenseRecipe.QueryHash}
	r.mu.Unlock()
	return engine, nil
}

func poolConfig(template, name string) (*pgxpool.Config, error) {
	if strings.Count(template, "{database}") != 1 {
		return nil, errors.New("corpus URL requires one database placeholder")
	}
	cfg, err := pgxpool.ParseConfig(strings.Replace(template, "{database}", name, 1))
	if err != nil {
		return nil, errors.New("invalid corpus URL template")
	}
	if cfg.ConnConfig.Database != name {
		return nil, errors.New("corpus URL placeholder must select the database")
	}
	cfg.MaxConns = 4
	cfg.MinConns = 0
	cfg.MinIdleConns = 0
	return cfg, nil
}

func databaseGone(err error) bool {
	if errors.Is(err, retrieval.ErrReleaseGone) || errors.Is(err, puddle.ErrClosedPool) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "3D000" || pgErr.Code == "57P01" || pgErr.Code == "57P04")
}

func recipeAllowed(hash string, loopback bool) bool {
	return hash != embedding.TestRecipeHash || loopback
}
