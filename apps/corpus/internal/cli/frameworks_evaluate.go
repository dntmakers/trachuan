package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"danny.vn/trachuan/internal/builderurl"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"

	lawbuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (d *frameworkDatabase) Evaluate(ctx context.Context, req build.EvaluationRequest) (build.EvaluationResult, error) {
	query, err := newFrameworkQueryEmbedderWithURL(d.queryURL)
	if err != nil {
		return build.EvaluationResult{}, err
	}
	cache := evaluate.NewQueryCache(query)
	if err = cache.Prepare(ctx, req.Cases); err != nil {
		return build.EvaluationResult{}, err
	}
	open := func(ctx context.Context, conn *pgx.Conn, key []byte) (evaluate.Engine, func(), error) {
		return openFrameworkEvaluation(ctx, conn, key, cache, d.table)
	}
	return evaluate.Restored(ctx, req, d.restore, open)
}

func (d *frameworkDatabase) restore(ctx context.Context, req build.DatabaseRequest, suffix string, temporary bool, use func(context.Context, *pgx.Conn) error) error {
	if !regexp.MustCompile(`^[0-9]{8}(_[0-9]{1,2})?$`).MatchString(req.Rel) || req.WorkDir == "" || req.RunID == "" || !regexp.MustCompile(`^_eval(_mut_[0-9]+)?$`).MatchString(suffix) || temporary != (suffix != "_eval") {
		return fmt.Errorf("invalid evaluation database identity")
	}
	if d.builderErr != nil {
		return d.builderErr
	}
	if err := localFrameworkDatabase(d.cfg.BuilderURL); err != nil {
		return err
	}
	if d.restoreErr != nil {
		return d.restoreErr
	}
	cfg := d.cfg
	if req.TempDir != "" {
		cfg.TempDir = req.TempDir
	}
	if cfg.TempDir == "" {
		return fmt.Errorf("frameworks temporary directory is required")
	}
	if cfg.PgRestore == "" {
		return fmt.Errorf("pg_restore path is required")
	}
	marker := frameworkDatabaseMarker{req.WorkDir, req.Rel, req.RunID}
	raw, err := json.Marshal(marker)
	if err != nil {
		return fmt.Errorf("encode evaluation marker: %w", err)
	}
	name := "frameworks_" + req.Rel + suffix
	withDatabase := lawbuild.WithDatabase
	if temporary {
		withDatabase = lawbuild.WithTemporaryDatabase
	}
	err = withDatabase(ctx, cfg, name, string(raw), marker.owns, func(ctx context.Context, conn *pgx.Conn) error {
		if restoreErr := lawbuild.RestoreFrameworksChecked(ctx, cfg, name, req.DumpPath, req.DumpSHA256); restoreErr != nil {
			return fmt.Errorf("restore evaluation copy: %w", &frameworkEmbedError{cause: restoreErr})
		}
		return use(ctx, conn)
	})
	if err != nil {
		return fmt.Errorf("evaluation database: %w", &frameworkEmbedError{cause: err})
	}
	return nil
}

func openFrameworkEvaluation(ctx context.Context, conn *pgx.Conn, key []byte, query retrieval.Embedder, table parse.Table) (evaluate.Engine, func(), error) {
	registry, err := embedding.EmbeddedRegistry()
	if err != nil {
		return nil, nil, fmt.Errorf("load embedding registry: %w", err)
	}
	config, err := builderurl.PoolConfigFromConn(conn.Config())
	if err != nil {
		return nil, nil, fmt.Errorf("configure evaluation database: %w", &frameworkEmbedError{cause: err})
	}
	config.MaxConns = int32(evaluate.InvariantConcurrency())
	config.ConnConfig.Tracer = evaluate.CauseTracer{}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, nil, fmt.Errorf("open evaluation database: %w", &frameworkEmbedError{cause: err})
	}
	engine, err := evaluate.OpenWithFailureCauses(ctx, func(ctx context.Context) (evaluate.Engine, error) {
		return serve.Open(ctx, pool, query, serve.Options{CursorKey: key, ParserTable: table, Pair: serve.PinWriter(registry)})
	})
	if err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("open evaluation engine: %w", &frameworkEmbedError{cause: err})
	}
	return evaluate.WithFailureCauses(engine), pool.Close, nil
}
