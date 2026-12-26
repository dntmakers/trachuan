//go:build frameworksproof

package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path/filepath"
	"sync"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	lawbuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
)

var (
	errProofTool        = proof.WithCode(proof.CodeRuntime, errors.New("proof database tool unavailable"))
	errProofLexical     = proof.WithCode(proof.CodeRuntime, errors.New("missing lexical runtime provenance"))
	errProofDumpBinding = proof.WithCode(proof.CodeRestore, errors.New("dump does not match its binding"))
)

type proofConnection struct {
	resources *proofdb.Resources
	failures  *proofFailures
}

type proofDatabase struct {
	session     *proofdb.Session
	work        string
	cfg         lawbuild.Config
	table       parse.Table
	query       retrieval.Embedder
	dumpTool    func(context.Context, lawbuild.Config, string, string) error
	restoreTool func(context.Context, lawbuild.Config, string, string, string) error
	mu          sync.Mutex
	connections map[*pgx.Conn]proofConnection
}

func newProofDatabase(session *proofdb.Session, work string, cfg lawbuild.Config, table parse.Table, query retrieval.Embedder) *proofDatabase {
	return &proofDatabase{
		session: session, work: work, cfg: cfg, table: table, query: query,
		dumpTool: lawbuild.DumpDatabase, restoreTool: lawbuild.RestoreFrameworksChecked,
		connections: map[*pgx.Conn]proofConnection{},
	}
}

func (d *proofDatabase) Build(ctx context.Context, req build.DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	if req.WorkDir != d.work || req.DumpPath == "" || load == nil {
		return proofdb.ErrBinding
	}
	tempDir, err := d.tempDir(req.TempDir, d.cfg.PgDump)
	if err != nil {
		return err
	}
	if req.Runtime["go"] == "" || req.Runtime["golang.org/x/text"] == "" {
		return errProofLexical
	}
	failures := newProofFailures(ctx, proof.CodeBuild)
	return failures.settle(d.withConnection(ctx, req.Rel, req.RunID, failures, func(ctx context.Context, conn *pgx.Conn, resources *proofdb.Resources) error {
		if loadErr := load(ctx, conn); loadErr != nil {
			return loadErr
		}
		return resources.WithTool(ctx, func(ctx context.Context, cfg lawbuild.Config, name string) error {
			cfg.TempDir = tempDir
			return failures.record(proof.CodeBuild, d.dumpTool(ctx, cfg, name, req.DumpPath))
		})
	}))
}

func (d *proofDatabase) Evaluate(ctx context.Context, req build.EvaluationRequest) (build.EvaluationResult, error) {
	if req.WorkDir != d.work || !releaseverify.ValidFrameworksRelease(req.Rel) || req.DumpPath != d.dumpPath(req.Rel) {
		return build.EvaluationResult{}, proofdb.ErrBinding
	}
	failures := newProofFailures(ctx, proof.CodeRestore)
	dump, err := proof.BindFile(ctx, d.work, proofDumpKey(req.Rel))
	if err != nil {
		return build.EvaluationResult{}, failures.settle(proof.WithCode(proof.CodeRestore, err))
	}
	if dump.SHA256 != req.DumpSHA256 {
		return build.EvaluationResult{}, errProofDumpBinding
	}
	restore := func(ctx context.Context, request build.DatabaseRequest, _ string, _ bool, use func(context.Context, *pgx.Conn) error) error {
		return failures.record(failures.code, d.restore(ctx, request, dump, failures, use))
	}
	open := func(ctx context.Context, conn *pgx.Conn, key []byte) (evaluate.Engine, func(), error) {
		engine, closeEngine, openErr := d.openEngine(ctx, conn, key, evaluate.InvariantConcurrency())
		if openErr != nil {
			return nil, nil, failures.record(failures.code, openErr)
		}
		return evaluate.WithFailureCauses(engine), closeEngine, nil
	}
	result, err := evaluate.Restored(ctx, req, restore, open)
	failures.recordMutations(result.Invariant)
	if err = failures.settle(err); err != nil {
		return build.EvaluationResult{}, err
	}
	return result, nil
}

func (d *proofDatabase) OpenCalibration(ctx context.Context, conn *pgx.Conn) (build.CalibrationEngine, func(), error) {
	known, err := d.connection(conn)
	if err != nil {
		return nil, nil, err
	}
	key, err := proofRandom(32)
	if err != nil {
		return nil, nil, known.failures.record(known.failures.code, err)
	}
	engine, closeEngine, err := d.openEngine(ctx, conn, key, 1)
	if err != nil {
		return nil, nil, known.failures.record(known.failures.code, err)
	}
	return evaluate.WithFailureCauses(engine), closeEngine, nil
}

func (d *proofDatabase) Restore(ctx context.Context, rel string, dump proof.Member, use func(context.Context, proof.RestoredDatabase) error) error {
	if use == nil || !releaseverify.ValidFrameworksRelease(rel) {
		return proofdb.ErrBinding
	}
	attempt, err := proofRandom(16)
	if err != nil {
		return err
	}
	failures := newProofFailures(ctx, proof.CodeRestore)
	request := build.DatabaseRequest{Rel: rel, RunID: hex.EncodeToString(attempt)}
	return failures.settle(d.restore(ctx, request, dump, failures, func(ctx context.Context, conn *pgx.Conn) error {
		return use(ctx, proof.RestoredDatabase{Conn: conn, OpenEngine: func(ctx context.Context) (*serve.Engine, func(), error) {
			key, openErr := proofRandom(32)
			if openErr != nil {
				return nil, nil, failures.record(failures.code, openErr)
			}
			engine, closeEngine, openErr := d.openEngine(ctx, conn, key, evaluate.InvariantConcurrency())
			return engine, closeEngine, failures.record(failures.code, openErr)
		}})
	}))
}

func (d *proofDatabase) restore(ctx context.Context, req build.DatabaseRequest, dump proof.Member, failures *proofFailures, use func(context.Context, *pgx.Conn) error) error {
	tempDir, err := d.tempDir(req.TempDir, d.cfg.PgRestore)
	if err != nil {
		return err
	}
	if err = d.checkDump(ctx, req.Rel, dump); err != nil {
		return err
	}
	return d.withConnection(ctx, req.Rel, req.RunID, failures, func(ctx context.Context, conn *pgx.Conn, resources *proofdb.Resources) error {
		restoreErr := resources.WithTool(ctx, func(ctx context.Context, cfg lawbuild.Config, name string) error {
			cfg.TempDir = tempDir
			return failures.record(proof.CodeRestore, d.restoreTool(ctx, cfg, name, d.dumpPath(req.Rel), dump.SHA256))
		})
		if restoreErr != nil {
			return restoreErr
		}
		if restoreErr = d.checkDump(ctx, req.Rel, dump); restoreErr != nil {
			return restoreErr
		}
		return use(ctx, conn)
	})
}

func (d *proofDatabase) withConnection(ctx context.Context, rel, attempt string, failures *proofFailures, use func(context.Context, *pgx.Conn, *proofdb.Resources) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.session.WithDatabase(ctx, rel, attempt, func(ctx context.Context, conn *pgx.Conn, resources *proofdb.Resources) error {
		d.mu.Lock()
		d.connections[conn] = proofConnection{resources: resources, failures: failures}
		d.mu.Unlock()
		defer func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			delete(d.connections, conn)
		}()
		return use(ctx, conn, resources)
	})
}

func (d *proofDatabase) connection(conn *pgx.Conn) (proofConnection, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	known, ok := d.connections[conn]
	if !ok {
		return proofConnection{}, proofdb.ErrBinding
	}
	return known, nil
}

func (d *proofDatabase) openEngine(ctx context.Context, conn *pgx.Conn, key []byte, maxConns int) (*serve.Engine, func(), error) {
	known, err := d.connection(conn)
	if err != nil {
		return nil, nil, err
	}
	registry, err := embedding.EmbeddedRegistry()
	if err != nil {
		return nil, nil, err
	}
	pool, err := known.resources.OpenPoolWith(ctx, proofdb.PoolSettings{MaxConns: int32(maxConns), Tracer: proofTracer{failures: known.failures}})
	if err != nil {
		return nil, nil, err
	}
	engine, err := serve.Open(ctx, pool, proofQueryEmbedder{source: d.query, failures: known.failures}, serve.Options{CursorKey: key, ParserTable: d.table, Pair: serve.PinWriter(registry)})
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return engine, pool.Close, nil
}

func (d *proofDatabase) checkDump(ctx context.Context, rel string, dump proof.Member) error {
	return proof.WithCode(proof.CodeRestore, proof.VerifyMember(ctx, d.work, proofDumpKey(rel), dump))
}

func (d *proofDatabase) dumpPath(rel string) string {
	return filepath.Join(d.work, filepath.FromSlash(proofDumpKey(rel)))
}

func (d *proofDatabase) tempDir(requested, tool string) (string, error) {
	if requested == "" {
		requested = d.cfg.TempDir
	}
	if requested == "" || tool == "" {
		return "", errProofTool
	}
	return requested, nil
}

func proofDumpKey(rel string) string { return rel + "/build/frameworks.dump" }

func proofRandom(size int) ([]byte, error) {
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		return nil, proof.WithCode(proof.CodeInternal, err)
	}
	return data, nil
}
