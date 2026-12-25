//go:build frameworksproof

package cli

import (
	"context"
	"errors"
	"slices"
	"sync"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errProofMutation = errors.New("proof mutation failed")

func codedProofFailure(ctx context.Context, code string, err error) error {
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return errors.Join(ctxErr, err)
	}
	if staticProofFailure(err) {
		return proof.WithCode(proof.CodeBuild, err)
	}
	return proof.StepFailure(code, err)
}

func staticProofFailure(err error) bool {
	switch e := err.(type) {
	case *build.StaticEvaluationError:
		return true
	case interface{ Unwrap() []error }:
		causes := e.Unwrap()
		return len(causes) != 0 && !slices.ContainsFunc(causes, func(cause error) bool { return !staticProofFailure(cause) })
	case interface{ Unwrap() error }:
		return staticProofFailure(e.Unwrap())
	}
	return false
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
