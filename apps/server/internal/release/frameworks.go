package release

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (r *Resolver) prefix(country string) string {
	if r.Frameworks != nil {
		return "frameworks_"
	}
	return "corpus_" + country + "_"
}

func (r *Resolver) validName(country, name string) bool {
	if r.Frameworks != nil {
		return regexp.MustCompile(`^frameworks_[0-9]{8}(_[0-9]{1,2})?$`).MatchString(name)
	}
	return validDBName(country, name)
}

func (r *Resolver) openFrameworks(ctx context.Context, name string, entry *cacheEntry) error {
	if r.OpenFrameworks != nil {
		engine, closePool, err := r.OpenFrameworks(ctx, name)
		r.mu.Lock()
		entry.frameworks, entry.closePool = engine, closePool
		r.mu.Unlock()
		return err
	}
	if r.EmbedderFor == nil {
		return errors.New("missing frameworks embedder factory")
	}
	cfg, err := frameworksPoolConfig(r.URLTemplate, name)
	if err != nil {
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return serve.ErrUnavailable
	}
	r.mu.Lock()
	if r.closed || r.entries[name] != entry {
		r.mu.Unlock()
		pool.Close()
		return ErrExpired
	}
	entry.pool, entry.closePool = pool, pool.Close
	r.mu.Unlock()
	registry, err := embedding.EmbeddedRegistry()
	if err != nil {
		return fmt.Errorf("load embedding registry: %w", err)
	}
	query, options := registry.Service().Query, *r.Frameworks
	options.Pair = serve.PinService(registry)
	engine, err := serve.Open(ctx, pool, r.EmbedderFor(query.Hash(), query), options)
	if err != nil {
		return err
	}
	release := engine.Release()
	if release != strings.TrimPrefix(name, "frameworks_") {
		return serve.ErrUnavailable
	}
	var oid uint32
	if err := pool.QueryRow(ctx, "SELECT oid FROM pg_database WHERE datname = current_database()").Scan(&oid); err != nil {
		return fmt.Errorf("read frameworks database identity: %w", err)
	}
	r.mu.Lock()
	entry.frameworks = engine
	entry.identity = ServingIdentity{Database: name, OID: oid, Release: release, QueryHash: engine.QueryRecipeHash()}
	r.mu.Unlock()
	return nil
}

func frameworksPoolConfig(template, name string) (*pgxpool.Config, error) {
	cfg, err := poolConfig(template, name)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error { return schema.CheckLogSettings(ctx, conn) }
	return cfg, nil
}
