//go:build frameworksproof

package cli

import (
	"context"
	"errors"
	"slices"
	"sync"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	errProofTimedOut = errors.New("proof operation timed out")
	errProofMutation = errors.New("proof mutation failed")
)

func codedProofFailure(ctx context.Context, code string, err error) error {
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return errors.Join(ctxErr, err)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return timedOutProofFailure(code, err)
	}
	var static *build.StaticEvaluationError
	if errors.As(err, &static) {
		return proof.WithCode(proof.CodeBuild, err)
	}
	var coded build.ProofCoded
	if errors.As(err, &coded) {
		return err
	}
	return proof.WithCode(code, err)
}

func timedOutProofFailure(code string, err error) error {
	if known := proof.Code(err); known != proof.CodeCancelled {
		code = known
	}
	timedOut := proof.WithCode(code, errProofTimedOut)
	if errors.Is(err, proofdb.ErrCleanup) {
		return errors.Join(timedOut, proofdb.ErrCleanup)
	}
	return timedOut
}

type proofFailures struct {
	ctx  context.Context
	code string
	mu   sync.Mutex
	errs []error
}

func newProofFailures(ctx context.Context, code string) *proofFailures {
	return &proofFailures{ctx: ctx, code: code}
}

func (f *proofFailures) record(code string, err error) error {
	err = codedProofFailure(f.ctx, code, err)
	if err != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.errs = append(f.errs, err)
	}
	return err
}

func (f *proofFailures) recordMutations(result build.InvariantResult) {
	for _, caller := range result.Callers {
		for _, failure := range caller.Failures {
			if failure.Operation == "mutation" || failure.Cause.SQLState != "" {
				_ = f.record(f.code, errProofMutation)
			}
		}
	}
}

func (f *proofFailures) settle(err error) error {
	err = codedProofFailure(f.ctx, f.code, err)
	f.mu.Lock()
	defer f.mu.Unlock()
	return errors.Join(append(slices.Clone(f.errs), err)...)
}

type proofTracer struct {
	evaluate.CauseTracer
	failures *proofFailures
}

func (t proofTracer) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryEndData) {
	t.CauseTracer.TraceQueryEnd(ctx, conn, data)
	_ = t.failures.record(t.failures.code, data.Err)
}

func (t proofTracer) TraceConnectEnd(ctx context.Context, data pgx.TraceConnectEndData) {
	t.CauseTracer.TraceConnectEnd(ctx, data)
	_ = t.failures.record(t.failures.code, data.Err)
}

func (proofTracer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	return ctx
}

func (t proofTracer) TraceAcquireEnd(_ context.Context, _ *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	_ = t.failures.record(t.failures.code, data.Err)
}

type proofQueryEmbedder struct {
	source   retrieval.Embedder
	failures *proofFailures
}

func (e proofQueryEmbedder) Recipe(ctx context.Context) (embedding.Recipe, error) {
	recipe, err := e.source.Recipe(ctx)
	return recipe, e.failures.record(proof.CodeRuntime, err)
}

func (e proofQueryEmbedder) Embed(ctx context.Context, text string) (embedding.Vector, error) {
	vector, err := e.source.Embed(ctx, text)
	return vector, e.failures.record(proof.CodeRuntime, err)
}

type proofDocumentEmbedder struct{ build.Embedder }

func (e proofDocumentEmbedder) Check(ctx context.Context) error {
	return codedProofFailure(ctx, proof.CodeRuntime, e.Embedder.Check(ctx))
}

func (e proofDocumentEmbedder) Build(ctx context.Context, key string, chunks []build.Chunk, hash string) (build.EmbedResult, error) {
	result, err := e.Embedder.Build(ctx, key, chunks, hash)
	return result, codedProofFailure(ctx, proof.CodeRuntime, err)
}
